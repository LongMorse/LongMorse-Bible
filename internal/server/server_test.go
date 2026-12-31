package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LongMorse/LongMorse-Bible/internal/cache"
	"github.com/LongMorse/LongMorse-Bible/internal/config"
	"github.com/LongMorse/LongMorse-Bible/internal/server"
	"github.com/LongMorse/LongMorse-Bible/internal/upstream"
)

const mockManifest = `{
  "translations": {
    "eng_bsb": {
      "name": {"english": "Berean Standard Bible", "english_abbrev": "BSB"},
      "year": 2020,
      "direction": "ltr",
      "copyright": {"licenses": [{"license": "public"}]},
      "tags": ["recommended"],
      "books_ot": [],
      "books_nt": ["3jn"]
    },
    "eng_webu": {
      "name": {"english": "World English Bible (Updated)", "english_abbrev": "WEBU"},
      "year": 1997,
      "direction": "ltr",
      "copyright": {"licenses": [{"license": "public"}]},
      "tags": [],
      "books_ot": [],
      "books_nt": ["3jn"]
    },
    "eng_kjv": {
      "name": {"english": "King James Version", "english_abbrev": "KJV"},
      "year": 1769,
      "direction": "ltr",
      "copyright": {"licenses": [{"license": "public"}]},
      "tags": [],
      "books_ot": [],
      "books_nt": ["3jn"]
    },
    "eng_prop": {
      "name": {"english": "Proprietary Bible", "english_abbrev": "PROP"},
      "year": 2024,
      "direction": "ltr",
      "copyright": {"licenses": [{"license": "all-rights-reserved"}]},
      "tags": [],
      "books_ot": [],
      "books_nt": ["3jn"]
    },
    "spa_bib": {
      "name": {"english": "Open New Living Bible", "local": "Biblia Abierta", "english_abbrev": "ONLB"},
      "year": 2008,
      "direction": "ltr",
      "copyright": {"licenses": [{"license": "cc-by-sa"}]},
      "tags": [],
      "books_ot": [],
      "books_nt": ["3jn"]
    }
  },
  "languages": {
    "eng": {"english": "English", "local": "English"},
    "spa": {"english": "Spanish", "local": "Español"}
  }
}`

const mockBookUSX = `<?xml version="1.0" encoding="utf-8"?>
<usx version="3.0">
  <chapter number="1" style="c" sid="3JN 1" />
  <para style="s1">Greeting</para>
  <para style="p"><verse number="1" style="v" sid="3JN 1:1" />The elder to Gaius.<verse eid="3JN 1:1" /></para>
</usx>`

func newTestServer(t *testing.T) *server.Server {
	t.Helper()
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/bibles/manifest.json":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("ETag", `"m1"`)
			_, _ = w.Write([]byte(mockManifest)) //nolint:errcheck // test server
		case strings.HasSuffix(r.URL.Path, "/usx/3jn.usx"):
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(mockBookUSX)) //nolint:errcheck // test server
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
	return server.New(upstream.NewRegistry(upstream.NewClient(upSrv.URL, bookCache)), promoted)
}

func assertStatusOK(t *testing.T, srv http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s = %d %s", path, rec.Code, rec.Body.String())
	}
	return rec
}

func TestServerEndpointsPromotedOrderAndFiltering(t *testing.T) {
	srv := newTestServer(t)
	manifestBody := assertHealthAndManifest(t, srv)
	assertBrowseSearchOutlineAndContent(t, srv)
	assertHelpAndBuiltInPlans(t, srv, manifestBody)
	assertKeySectionHeadings(t, srv, manifestBody)
}

func assertHealthAndManifest(t *testing.T, srv http.Handler) string {
	t.Helper()
	// Healthz + Manifest (including 304 on ETag).
	assertStatusOK(t, srv, "/v1/healthz")

	mRec := assertStatusOK(t, srv, "/v1/manifest")
	if !strings.Contains(mRec.Body.String(), `"id":"bible"`) {
		t.Fatalf("manifest missing bible id: %s", mRec.Body.String())
	}
	if !strings.Contains(mRec.Body.String(), `"canon":{"affectsOutline":true`) ||
		!strings.Contains(mRec.Body.String(), `"visibleForWork":{"canonicalWorkId":"bible-usx"}`) {
		t.Fatalf("manifest canon setting missing affectsOutline/visibleForWork: %s", mRec.Body.String())
	}
	r304 := httptest.NewRequest(http.MethodGet, "/v1/manifest", nil)
	r304.Header.Set("If-None-Match", mRec.Header().Get("ETag"))
	m304 := httptest.NewRecorder()
	srv.ServeHTTP(m304, r304)
	if m304.Code != http.StatusNotModified {
		t.Fatalf("manifest 304 = %d", m304.Code)
	}
	return mRec.Body.String()
}

func assertBrowseSearchOutlineAndContent(t *testing.T, srv http.Handler) {
	t.Helper()
	// Browse English: promoted order eng_webu before eng_bsb; eng_kjv in obsolete group; eng_prop excluded.
	body := assertStatusOK(t, srv, "/v1/browse?node=lang:eng").Body.String()
	webuIdx := strings.Index(body, `"id":"eng_webu"`)
	bsbIdx := strings.Index(body, `"id":"eng_bsb"`)
	if webuIdx < 0 || bsbIdx < 0 || webuIdx > bsbIdx {
		t.Fatalf("expected eng_webu promoted before eng_bsb: %s", body)
	}
	if strings.Contains(body, `"id":"eng_prop"`) {
		t.Fatalf("proprietary license must be excluded: %s", body)
	}
	if strings.Contains(body, `"id":"eng_kjv"`) || !strings.Contains(body, `"id":"obsolete:eng"`) {
		t.Fatalf("expected eng_kjv moved under obsolete:eng: %s", body)
	}

	// Search metadata-only.
	if sBody := assertStatusOK(t, srv, "/v1/search?q=spa_bib").Body.String(); !strings.Contains(sBody, `"id":"spa_bib"`) {
		t.Fatalf("search spa_bib = %s", sBody)
	}

	// Outline + Content.
	oBody := assertStatusOK(t, srv, "/v1/outline/eng_bsb?bible.canon=protestant").Body.String()
	if !strings.Contains(oBody, `"unitId":"eng_bsb/3jn/1"`) || !strings.Contains(oBody, `"canonicalWorkId":"bible-usx"`) {
		t.Fatalf("outline = %s", oBody)
	}
	cRec := assertStatusOK(t, srv, "/v1/content/eng_bsb/3jn/1")
	if cRec.Header().Get("Content-Type") != "application/vnd.longmorse.doc+json" || !strings.Contains(cRec.Body.String(), "The elder to Gaius.") {
		t.Fatalf("content ct=%q %s", cRec.Header().Get("Content-Type"), cRec.Body.String())
	}

	// Path traversal rejected.
	badRec := httptest.NewRecorder()
	srv.ServeHTTP(badRec, httptest.NewRequest(http.MethodGet, "/v1/browse?node=../etc", nil))
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("traversal browse = %d, want 400", badRec.Code)
	}
}

func assertHelpAndBuiltInPlans(t *testing.T, srv http.Handler, manifestBody string) {
	t.Helper()
	// Help endpoint returns HelpDocument with Five Day and Vanderbilt RCL attributions.
	hBody := assertStatusOK(t, srv, "/v1/help").Body.String()
	if !strings.Contains(hBody, `"id":"copyright"`) ||
		!strings.Contains(hBody, "Five Day Bible Reading Program") ||
		!strings.Contains(hBody, "Vanderbilt Divinity Library Revised Common Lectionary") {
		t.Fatalf("help missing copyright/attribution = %s", hBody)
	}

	// five-day-2027 and rcl are registered by default; RCL settings declared in manifest.
	plansBody := assertStatusOK(t, srv, "/v1/browse?node=plans").Body.String()
	if !strings.Contains(plansBody, `"id":"plan:five-day-2027"`) || !strings.Contains(plansBody, `"id":"plan:rcl"`) {
		t.Fatalf("plans browse missing built-in plans: %s", plansBody)
	}
	if !strings.Contains(manifestBody, `"showDailyReadings"`) ||
		!strings.Contains(manifestBody, `"otTrack"`) ||
		!strings.Contains(manifestBody, `"includeOptionalVerses"`) {
		t.Fatalf("manifest missing RCL settings: %s", manifestBody)
	}
	ntOutline := assertStatusOK(t, srv, "/v1/outline/plan/five-day-2027/eng_bsb?bible.fiveDayTrack=nt").Body.String()
	if strings.Contains(ntOutline, "gen-1-2") || !strings.Contains(ntOutline, "mrk-1") {
		t.Fatalf("five-day nt outline unexpected: %s", ntOutline)
	}
	rclOutline := assertStatusOK(t, srv, "/v1/outline/plan/rcl/eng_bsb?bible.showDailyReadings=false&bible.otTrack=complementary").Body.String()
	if !strings.Contains(rclOutline, `"topBarNavDepth":3`) ||
		!strings.Contains(rclOutline, `/first-comp"`) ||
		strings.Contains(rclOutline, `/first-sc"`) {
		t.Fatalf("rcl outline unexpected: %s", rclOutline[:min(len(rclOutline), 500)])
	}
}

func assertKeySectionHeadings(t *testing.T, srv http.Handler, manifestBody string) {
	t.Helper()
	// keySectionHeadings defaults to visual-only and switches to keyed strictly on "true".
	if !strings.Contains(manifestBody, `"keySectionHeadings"`) || !strings.Contains(manifestBody, `"visibleWhen"`) {
		t.Fatalf("manifest missing keySectionHeadings/visibleWhen: %s", manifestBody)
	}
	if body := assertStatusOK(t, srv, "/v1/content/eng_bsb/3jn/1").Body.String(); !strings.Contains(body, `"annotationType":"heading","label":"Greeting","playability":"visual-only"`) {
		t.Fatalf("default content should have visual-only heading, got %s", body)
	}
	if body := assertStatusOK(t, srv, "/v1/content/eng_bsb/3jn/1?bible.keySectionHeadings=yes").Body.String(); !strings.Contains(body, `"annotationType":"heading","label":"Greeting","playability":"visual-only"`) {
		t.Fatalf("non-true query should keep visual-only heading, got %s", body)
	}
	if body := assertStatusOK(t, srv, "/v1/content/eng_bsb/3jn/1?bible.keySectionHeadings=true").Body.String(); !strings.Contains(body, `"annotationType":"heading","label":"Greeting","playability":"keyed"`) {
		t.Fatalf("keySectionHeadings=true should emit keyed heading, got %s", body)
	}
}
