package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LongMorse/LongMorse-Bible/internal/cache"
	"github.com/LongMorse/LongMorse-Bible/internal/config"
	"github.com/LongMorse/LongMorse-Bible/internal/plans"
	"github.com/LongMorse/LongMorse-Bible/internal/server"
	"github.com/LongMorse/LongMorse-Bible/internal/upstream"
	"github.com/LongMorse/LongMorse-Bible/internal/usx"
)

const planTestManifest = `{
  "translations": {
    "eng_bsb": {
      "name": {"english": "Berean Standard Bible", "english_abbrev": "BSB"},
      "year": 2020,
      "direction": "ltr",
      "copyright": {"licenses": [{"license": "cc-by"}]},
      "tags": ["recommended"],
      "books_ot": ["psa", "gen"],
      "books_nt": ["mat"]
    },
    "eng_webu": {
      "name": {"english": "World English Bible Updated", "english_abbrev": "WEBU"},
      "year": 1997,
      "direction": "ltr",
      "copyright": {"licenses": [{"license": "public"}]},
      "tags": [],
      "books_ot": ["gen"],
      "books_nt": ["mat"]
    },
    "eng_old": {
      "name": {"english": "Old English Bible", "english_abbrev": "OLD"},
      "year": 1769,
      "direction": "ltr",
      "copyright": {"licenses": [{"license": "public"}]},
      "tags": ["obsolete"],
      "books_ot": ["gen"],
      "books_nt": []
    }
  },
  "languages": {
    "eng": {"english": "English", "local": "English"}
  }
}`

const planGenUSX = `<?xml version="1.0" encoding="utf-8"?>
<usx version="3.0">
  <chapter number="1" style="c" sid="GEN 1" />
  <para style="s1">Creation</para>
  <para style="p"><verse number="1" style="v" sid="GEN 1:1" />In the beginning.<verse eid="GEN 1:1" /></para>
  <para style="p"><verse number="2" style="v" sid="GEN 1:2" />Optional verse.<verse eid="GEN 1:2" /></para>
  <para style="p"><verse number="3" style="v" sid="GEN 1:3" />Let there be light.<verse eid="GEN 1:3" /></para>
  <chapter eid="GEN 1" />
</usx>`

func testPlanRegistry(t *testing.T) *plans.Registry {
	t.Helper()
	reg, err := plans.NewRegistry(plans.ReadingPlan{
		ID:          "five-day-test",
		Title:       "Five Day Test Plan",
		Attribution: "Test Credit",
		Sections: []plans.PlanSection{
			{
				ID:    "w01",
				Title: "Week 1",
				Entries: []plans.PlanEntry{
					{
						ID:    "w01-d1",
						Title: "Day 1",
						Readings: []plans.PlanReading{
							{
								ID:    "gen-1",
								Title: "Genesis 1:1, 3",
								Ranges: []plans.PassageRef{
									{Book: "gen", Chapter: 1, VerseFrom: 1, VerseTo: 1},
									{Book: "gen", Chapter: 1, VerseFrom: 2, VerseTo: 2, Optional: true},
									{Book: "gen", Chapter: 1, VerseFrom: 3, VerseTo: 3},
								},
							},
							{
								ID:     "opt-only",
								Title:  "Optional Only",
								Ranges: []plans.PassageRef{{Book: "gen", Chapter: 1, VerseFrom: 2, VerseTo: 2, Optional: true}},
							},
							{
								ID:     "missing-book",
								Title:  "Tobit 1",
								Ranges: []plans.PassageRef{{Book: "tob", Chapter: 1}},
							},
							{
								ID:     "tracked-semi",
								Title:  "Psalm 1",
								Tracks: []string{"semi-continuous"},
								Ranges: []plans.PassageRef{{Book: "psa", Chapter: 1}},
							},
							{
								ID:     "empty-slice",
								Title:  "Genesis 1:99",
								Ranges: []plans.PassageRef{{Book: "gen", Chapter: 1, VerseFrom: 99, VerseTo: 99}},
							},
						},
					},
					{
						ID:      "w01-daily",
						Title:   "Daily Entry",
						IsDaily: true,
						Readings: []plans.PlanReading{
							{
								ID:     "mat-5",
								Title:  "Matthew 5",
								Ranges: []plans.PassageRef{{Book: "mat", Chapter: 5}},
							},
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	return reg
}

func newPlanTestServer(t *testing.T, bookFetchCount *atomic.Int32, matStatus int, genOverride string) *server.Server {
	t.Helper()
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/bibles/manifest.json":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("ETag", `"m1"`)
			_, _ = w.Write([]byte(planTestManifest)) //nolint:errcheck // test server
		case strings.HasSuffix(r.URL.Path, "/usx/gen.usx"):
			bookFetchCount.Add(1)
			if genOverride != "" {
				w.Header().Set("Content-Type", "application/xml")
				_, _ = w.Write([]byte(genOverride)) //nolint:errcheck // test server
				return
			}
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(planGenUSX)) //nolint:errcheck // test server
		case strings.HasSuffix(r.URL.Path, "/usx/mat.usx"):
			bookFetchCount.Add(1)
			w.WriteHeader(matStatus)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(upSrv.Close)

	bookCache, err := cache.NewDiskLRU(t.TempDir(), 1024*1024, 16)
	if err != nil {
		t.Fatalf("NewDiskLRU: %v", err)
	}
	promoted, err := config.LoadPromoted()
	if err != nil {
		t.Fatalf("LoadPromoted: %v", err)
	}
	return server.NewWithPlans(upstream.NewRegistry(upstream.NewClient(upSrv.URL, bookCache)), promoted, testPlanRegistry(t))
}

func assertStatusCodes(t *testing.T, srv http.Handler, cases map[string]int) {
	t.Helper()
	for path, want := range cases {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Fatalf("GET %s = %d, want %d", path, rec.Code, want)
		}
	}
}

func TestReadingPlanBrowseSearchOutlineAndContent(t *testing.T) {
	var fetches atomic.Int32
	srv := newPlanTestServer(t, &fetches, http.StatusNotFound, "")

	assertPlanBrowseAndSearch(t, srv)
	assertPlanOutlines(t, srv)

	// Zero upstream book fetches across all browse, search, and outline calls.
	if got := fetches.Load(); got != 0 {
		t.Fatalf("expected 0 upstream book fetches during browse/search/outline, got %d", got)
	}

	assertStatusCodes(t, srv, map[string]int{
		"/v1/content/plan/a/b/c":                            http.StatusBadRequest,
		"/v1/content/plan/Bad/eng_bsb/w01-d1/gen-1":         http.StatusBadRequest,
		"/v1/content/plan/five-day-test/eng_bsb/w01-d1/nop": http.StatusNotFound,
		"/v1/content/plan/five-day-test/nope/w01-d1/gen-1":  http.StatusNotFound,
	})
	assertPlanContentOptionalToggle(t, srv)
	assertPlanNoticeDocs(t, srv)
	assertPlanUpstreamFailures(t)
}

func assertPlanBrowseAndSearch(t *testing.T, srv http.Handler) {
	t.Helper()
	// Browse root shows exactly two top-level groups: Translations by Language and Reading Plans.
	rootBody := assertStatusOK(t, srv, "/v1/browse").Body.String()
	if !strings.Contains(rootBody, `"id":"translations"`) ||
		!strings.Contains(rootBody, `"id":"plans"`) ||
		strings.Contains(rootBody, `"id":"lang:eng"`) {
		t.Fatalf("root browse unexpected: %s", rootBody)
	}
	if body := assertStatusOK(t, srv, "/v1/browse?node=translations").Body.String(); !strings.Contains(body, `"id":"lang:eng"`) {
		t.Fatalf("translations browse missing lang:eng: %s", body)
	}
	if body := assertStatusOK(t, srv, "/v1/browse?node=plans").Body.String(); !strings.Contains(body, `"id":"plan:five-day-test"`) {
		t.Fatalf("plans browse missing plan: %s", body)
	}
	if body := assertStatusOK(t, srv, "/v1/browse?node=plan:five-day-test").Body.String(); !strings.Contains(body, `"id":"plan:five-day-test/lang:eng"`) {
		t.Fatalf("plan browse missing lang: %s", body)
	}
	langBody := assertStatusOK(t, srv, "/v1/browse?node=plan:five-day-test/lang:eng").Body.String()
	if !strings.Contains(langBody, `"workRef":"plan/five-day-test/eng_bsb"`) ||
		!strings.Contains(langBody, `"acquisition":"on-demand"`) ||
		!strings.Contains(langBody, `"canonicalWorkId":"reading-plan/five-day-test"`) ||
		!strings.Contains(langBody, `"topBarNavDepth":3`) ||
		!strings.Contains(langBody, `"id":"plan:five-day-test/obsolete:eng"`) {
		t.Fatalf("plan lang browse unexpected: %s", langBody)
	}
	if body := assertStatusOK(t, srv, "/v1/browse?node=plan:five-day-test/obsolete:eng").Body.String(); !strings.Contains(body, `"workRef":"plan/five-day-test/eng_old"`) {
		t.Fatalf("plan obsolete browse unexpected: %s", body)
	}
	assertStatusCodes(t, srv, map[string]int{
		"/v1/browse?node=plan:Bad/ID":             http.StatusBadRequest,
		"/v1/browse?node=plan:missing":            http.StatusNotFound,
		"/v1/browse?node=plan:five-day-test/nope": http.StatusNotFound,
	})
	if sBody := assertStatusOK(t, srv, "/v1/search?q=five+day").Body.String(); !strings.Contains(sBody, `"id":"plan:five-day-test"`) {
		t.Fatalf("search missing plan: %s", sBody)
	}
}

func assertPlanOutlines(t *testing.T, srv http.Handler) {
	t.Helper()
	assertStatusCodes(t, srv, map[string]int{
		"/v1/outline/plan/only-two":              http.StatusBadRequest,
		"/v1/outline/plan/Bad/eng_bsb":           http.StatusBadRequest,
		"/v1/outline/plan/missing/eng_bsb":       http.StatusNotFound,
		"/v1/outline/plan/five-day-test/missing": http.StatusNotFound,
	})
	// Outline returns 3-level hierarchy, keeps missing book marked unavailable,
	// filters daily and track readings, and aligns canonicalUnitKey across translations.
	bsbOutline := assertStatusOK(t, srv, "/v1/outline/plan/five-day-test/eng_bsb?bible.showDailyReadings=false&bible.otTrack=semi-continuous").Body.String()
	if !strings.Contains(bsbOutline, `"topBarNavDepth":3`) ||
		!strings.Contains(bsbOutline, `"canonicalUnitKey":"w01-d1/gen-1"`) ||
		!strings.Contains(bsbOutline, `"Tobit 1 (unavailable)"`) ||
		strings.Contains(bsbOutline, `"w01-daily"`) ||
		!strings.Contains(bsbOutline, `"w01-d1/tracked-semi"`) {
		t.Fatalf("unexpected bsb outline: %s", bsbOutline)
	}
	webuOutline := assertStatusOK(t, srv, "/v1/outline/plan/five-day-test/eng_webu").Body.String()
	if !strings.Contains(webuOutline, `"canonicalWorkId":"reading-plan/five-day-test"`) ||
		!strings.Contains(webuOutline, `"canonicalUnitKey":"w01-d1/gen-1"`) {
		t.Fatalf("unexpected webu outline: %s", webuOutline)
	}
}

func assertPlanContentOptionalToggle(t *testing.T, srv http.Handler) {
	t.Helper()
	// Optional range toggle keeps surrounding block IDs stable (r0 and r2).
	// Default (omitted) includes optional verses; explicit false omits them.
	var docNoOpt, docWithOpt usx.Document
	if err := json.Unmarshal(assertStatusOK(t, srv, "/v1/content/plan/five-day-test/eng_bsb/w01-d1/gen-1?bible.includeOptionalVerses=false").Body.Bytes(), &docNoOpt); err != nil {
		t.Fatalf("decode docNoOpt: %v", err)
	}
	if err := json.Unmarshal(assertStatusOK(t, srv, "/v1/content/plan/five-day-test/eng_bsb/w01-d1/gen-1").Body.Bytes(), &docWithOpt); err != nil {
		t.Fatalf("decode docWithOpt: %v", err)
	}
	if len(docNoOpt.Blocks) != 3 || docNoOpt.Blocks[0].BlockID != "w01-d1-gen-1-r0-b-0001" || docNoOpt.Blocks[2].BlockID != "w01-d1-gen-1-r2-b-0001" {
		t.Fatalf("unexpected docNoOpt blocks: %+v", docNoOpt.Blocks)
	}
	if len(docWithOpt.Blocks) != 4 || docWithOpt.Blocks[2].BlockID != "w01-d1-gen-1-r1-b-0001" || docWithOpt.Blocks[3].BlockID != "w01-d1-gen-1-r2-b-0001" {
		t.Fatalf("unexpected docWithOpt blocks: %+v", docWithOpt.Blocks)
	}
}

func assertPlanNoticeDocs(t *testing.T, srv http.Handler) {
	t.Helper()
	// Missing book in manifest, all-optional disabled, empty verse slice, and upstream 404 all return 200 notice docs.
	for _, path := range []string{
		"/v1/content/plan/five-day-test/eng_bsb/w01-d1/missing-book",
		"/v1/content/plan/five-day-test/eng_bsb/w01-d1/opt-only?bible.includeOptionalVerses=false",
		"/v1/content/plan/five-day-test/eng_bsb/w01-d1/empty-slice",
		"/v1/content/plan/five-day-test/eng_bsb/w01-daily/mat-5",
	} {
		var notice usx.Document
		if err := json.Unmarshal(assertStatusOK(t, srv, path).Body.Bytes(), &notice); err != nil {
			t.Fatalf("decode notice for %s: %v", path, err)
		}
		if len(notice.Blocks) != 1 || notice.Blocks[0].Runs[0].AnnotationType != "notice" || notice.Blocks[0].Runs[0].Playability != "visual-only" {
			t.Fatalf("expected visual-only notice doc for %s, got %+v", path, notice)
		}
	}
}

func assertPlanUpstreamFailures(t *testing.T) {
	t.Helper()
	// Transient upstream 503 still returns 503 (never cached as missing).
	var f503 atomic.Int32
	srv503 := newPlanTestServer(t, &f503, http.StatusServiceUnavailable, "")
	rec503 := httptest.NewRecorder()
	srv503.ServeHTTP(rec503, httptest.NewRequest(http.MethodGet, "/v1/content/plan/five-day-test/eng_bsb/w01-daily/mat-5", nil))
	if rec503.Code != http.StatusServiceUnavailable && rec503.Code != http.StatusBadGateway {
		t.Fatalf("upstream 503 = %d, want 502/503", rec503.Code)
	}

	// Malformed XML returns 502 and evicts book.
	var fBad atomic.Int32
	srvBad := newPlanTestServer(t, &fBad, http.StatusNotFound, "<usx><broken")
	recBad := httptest.NewRecorder()
	srvBad.ServeHTTP(recBad, httptest.NewRequest(http.MethodGet, "/v1/content/plan/five-day-test/eng_bsb/w01-d1/gen-1", nil))
	if recBad.Code != http.StatusBadGateway {
		t.Fatalf("malformed xml = %d, want 502", recBad.Code)
	}
}
