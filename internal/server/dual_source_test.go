package server_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LongMorse/LongMorse-Bible/internal/cache"
	"github.com/LongMorse/LongMorse-Bible/internal/plans"
	"github.com/LongMorse/LongMorse-Bible/internal/server"
	"github.com/LongMorse/LongMorse-Bible/internal/upstream"
)

type dualCounters struct {
	helloBooks atomic.Int32
	helloChaps atomic.Int32
	helloFail  atomic.Bool
	helloBad   atomic.Bool
}

func newDualSourceHandler(t *testing.T, cnt *dualCounters) http.Handler {
	t.Helper()
	const helloManifest = `{"translations":[
		{"id":"ENGWEBP","name":"World English Bible","englishName":"World English Bible","shortName":"WEBP","language":"eng","textDirection":"ltr","license":{"publicDomain":true,"attribution":"not-required","commercialUse":"allowed","derivatives":"allowed","copyleft":false}}
	]}`
	const helloBooksJSON = `{"books":[{"id":"GEN","numberOfChapters":50},{"id":"WIS","numberOfChapters":19}]}`
	const helloChapJSON = `{"chapter":{"number":1,"content":[{"type":"verse","number":1,"content":["Love justice."]}]}}`

	helloSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/available_translations.json":
			_, _ = w.Write([]byte(helloManifest))
		case "/api/ENGWEBP/books.json":
			cnt.helloBooks.Add(1)
			_, _ = w.Write([]byte(helloBooksJSON))
		case "/api/ENGWEBP/WIS/1.json", "/api/ENGWEBP/GEN/1.json":
			cnt.helloChaps.Add(1)
			if cnt.helloFail.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if cnt.helloBad.Load() {
				_, _ = w.Write([]byte(`{bad`))
				return
			}
			_, _ = w.Write([]byte(helloChapJSON))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(helloSrv.Close)

	const fbManifest = `{"translations":{
		"engwebp":{"name":{"english":"World English Bible","english_abbrev":"WEBP"},"year":2020,"copyright":{"licenses":[{"license":"public"}]},"books_ot":["gen"],"books_nt":[]}
	},"languages":{"eng":{"english":"English","local":"English"}}}`
	const fbGenUSX = `<?xml version="1.0"?><usx version="3.0"><chapter number="1" style="c"/><para style="p"><verse number="1" style="v"/>Fallback Genesis.</para></usx>`

	fbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bibles/manifest.json":
			_, _ = w.Write([]byte(fbManifest))
		case "/bibles/engwebp/usx/gen.usx":
			_, _ = w.Write([]byte(fbGenUSX))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(fbSrv.Close)

	dir := t.TempDir()
	contentCache, err := cache.NewDiskLRU(filepath.Join(dir, "content"), 1024*1024, 100)
	if err != nil {
		t.Fatalf("content cache: %v", err)
	}
	metaCache, err := cache.NewDiskLRU(filepath.Join(dir, "metadata"), 1024*1024, 100)
	if err != nil {
		t.Fatalf("meta cache: %v", err)
	}
	helloClient := upstream.NewHelloAOClient(helloSrv.URL, contentCache, metaCache)
	fbClient := upstream.NewClient(fbSrv.URL, contentCache)
	fbClient.SetMetaCache(metaCache)
	planReg, err := plans.NewRegistry(plans.ReadingPlan{
		ID: "deut-test", Title: "Deut Test",
		Sections: []plans.PlanSection{{
			ID: "s1", Title: "S1",
			Entries: []plans.PlanEntry{{
				ID: "e1", Title: "E1",
				Readings: []plans.PlanReading{{
					ID: "wis-1", Title: "Wisdom 1",
					Ranges: []plans.PassageRef{{Book: "wis", Chapter: 1, VerseFrom: 1, VerseTo: 1}},
				}},
			}},
		}},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	return server.NewWithPlans(upstream.NewRegistry(helloClient, fbClient), map[string][]string{}, planReg)
}

func TestDualSourceBrowseDeuterocanonAndHelp(t *testing.T) {
	var cnt dualCounters
	srv := newDualSourceHandler(t, &cnt)

	// Browse & search with zero book/chapter fetches; helloao-only ID without '_' works.
	browseBody := assertStatusOK(t, srv, "/v1/browse?node=lang:eng").Body.String()
	if !strings.Contains(browseBody, `"id":"engwebp"`) {
		t.Fatalf("expected engwebp in lang:eng browse, got %s", browseBody)
	}
	searchBody := assertStatusOK(t, srv, "/v1/search?q=engwebp").Body.String()
	if !strings.Contains(searchBody, `"id":"engwebp"`) {
		t.Fatalf("expected engwebp in search, got %s", searchBody)
	}
	if cnt.helloBooks.Load() != 0 || cnt.helloChaps.Load() != 0 {
		t.Fatalf("expected zero book/chapter fetches during browse/search, got books=%d chaps=%d", cnt.helloBooks.Load(), cnt.helloChaps.Load())
	}

	// Regular /v1/content fetches chapter directly without blocking on books.json.
	contentBody := assertStatusOK(t, srv, "/v1/content/engwebp/wis/1").Body.String()
	if !strings.Contains(contentBody, "Love justice.") {
		t.Fatalf("expected deuterocanonical content, got %s", contentBody)
	}
	if cnt.helloBooks.Load() != 0 {
		t.Fatalf("expected regular /v1/content not to fetch books.json, got %d", cnt.helloBooks.Load())
	}

	// Catholic outline, browse drill-down & reading plan content serve deuterocanonical WIS via lazy books.json.
	browseBooks := assertStatusOK(t, srv, "/v1/browse?node=engwebp&bible.canon=catholic").Body.String()
	if !strings.Contains(browseBooks, `"id":"engwebp/wis"`) {
		t.Fatalf("expected engwebp/wis in browse books, got %s", browseBooks)
	}
	browseChaps := assertStatusOK(t, srv, "/v1/browse?node=engwebp/wis").Body.String()
	if !strings.Contains(browseChaps, `"id":"engwebp/wis/19"`) {
		t.Fatalf("expected 19 chapters in wis browse from books.json, got %s", browseChaps)
	}
	outlineBody := assertStatusOK(t, srv, "/v1/outline/engwebp?bible.canon=catholic").Body.String()
	if !strings.Contains(outlineBody, "engwebp/wis") {
		t.Fatalf("expected wis in catholic outline, got %s", outlineBody)
	}
	planBody := assertStatusOK(t, srv, "/v1/content/plan/deut-test/engwebp/e1/wis-1").Body.String()
	if !strings.Contains(planBody, "Love justice.") {
		t.Fatalf("expected deuterocanonical plan reading, got %s", planBody)
	}

	// Help links both bible.helloao.org and fetch.bible and mentions equivalent licenses in en and es.
	for _, lang := range []string{"en", "es"} {
		req := httptest.NewRequest(http.MethodGet, "/v1/help", nil)
		req.Header.Set("X-LongMorse-Language", lang)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		body := rec.Body.String()
		if rec.Code != http.StatusOK ||
			!strings.Contains(body, `"href":"https://bible.helloao.org/docs/reference/"`) ||
			!strings.Contains(body, `"href":"https://fetch.bible/access/manual/"`) ||
			!strings.Contains(body, "GNU FDL 1.3") {
			t.Fatalf("help (%s) missing expected links or license copy: code=%d body=%s", lang, rec.Code, body)
		}
	}
}

func TestDualSourceFallbackAndMalformedErrors(t *testing.T) {
	var cnt dualCounters
	srv := newDualSourceHandler(t, &cnt)

	// helloao 503 falls back to fetch.bible for shared GEN.
	cnt.helloFail.Store(true)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/content/engwebp/gen/1", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Fallback Genesis.") {
		t.Fatalf("expected fallback to fetch.bible, got %d %s", rec.Code, rec.Body.String())
	}

	// helloao 503 + fetch.bible 404 on WIS returns HTTP 503 (not permanent 404).
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/content/engwebp/wis/1", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on fallback 404, got %d %s", rec.Code, rec.Body.String())
	}

	// Malformed JSON returns HTTP 502 with upstream_invalid_content.
	cnt.helloFail.Store(false)
	cnt.helloBad.Store(true)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/content/engwebp/wis/1", nil))
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "upstream_invalid_content") {
		t.Fatalf("expected 502 upstream_invalid_content, got %d %s", rec.Code, rec.Body.String())
	}
}
