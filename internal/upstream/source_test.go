package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LongMorse/LongMorse-Bible/internal/cache"
	"github.com/LongMorse/LongMorse-Bible/internal/usx"
)

func TestHTTPErrorUnwrap(t *testing.T) {
	if !errors.Is(&HTTPError{StatusCode: http.StatusNotFound}, ErrNotFound) {
		t.Fatal("404 should unwrap to ErrNotFound")
	}
	if !errors.Is(&HTTPError{StatusCode: http.StatusTooManyRequests}, ErrUnavailable) {
		t.Fatal("429 should unwrap to ErrUnavailable")
	}
	if !errors.Is(&HTTPError{StatusCode: http.StatusBadGateway}, ErrUnavailable) {
		t.Fatal("502 should unwrap to ErrUnavailable")
	}
	err400 := &HTTPError{StatusCode: http.StatusBadRequest}
	if errors.Is(err400, ErrNotFound) || errors.Is(err400, ErrUnavailable) {
		t.Fatal("400 should not unwrap to ErrNotFound or ErrUnavailable")
	}
	if err400.Error() != "upstream HTTP 400" {
		t.Fatalf("unexpected Error(): %s", err400.Error())
	}
}

func TestNegativeCacheTTLAndEviction(t *testing.T) {
	now := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	nc := newNegativeCache(5*time.Minute, 2, func() time.Time { return now })

	nc.Add("k1")
	if !nc.Has("k1") {
		t.Fatal("expected k1 present")
	}
	now = now.Add(time.Minute)
	nc.Add("k2")
	now = now.Add(time.Minute)
	nc.Add("k3") // over cap 2; evicts oldest (k1)
	if nc.Has("k1") {
		t.Fatal("expected oldest key k1 evicted")
	}
	if !nc.Has("k2") || !nc.Has("k3") {
		t.Fatal("expected k2 and k3 retained")
	}
	now = now.Add(5 * time.Minute)
	if nc.Has("k2") {
		t.Fatal("expected k2 expired after TTL")
	}
}

func TestCircuitBreakerTransitions(t *testing.T) {
	now := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	cb := newCircuitBreaker(func() time.Time { return now })

	// Non-transient errors do not trip breaker.
	cb.RecordError(ErrNotFound)
	cb.RecordError(&HTTPError{StatusCode: http.StatusBadRequest})
	if !cb.Allow() {
		t.Fatal("breaker should stay closed on non-transient errors")
	}

	// transient -> transient -> 429 opens breaker (429 counts toward general transient limit 3).
	cb.RecordError(&HTTPError{StatusCode: http.StatusServiceUnavailable})
	cb.RecordError(&HTTPError{StatusCode: http.StatusBadGateway})
	cb.RecordError(&HTTPError{StatusCode: http.StatusTooManyRequests, RetryAfter: 10 * time.Minute})
	if cb.Allow() {
		t.Fatal("expected breaker open after 3 transient errors")
	}
	// Retry-After 10m clamped to 5m max.
	now = now.Add(4 * time.Minute)
	if cb.Allow() {
		t.Fatal("expected breaker still open at 4m")
	}
	now = now.Add(time.Minute)
	if !cb.Allow() {
		t.Fatal("expected 1 half-open probe allowed at 5m")
	}
	if cb.Allow() {
		t.Fatal("expected second concurrent half-open probe rejected")
	}
	// Probe failure re-opens breaker.
	cb.RecordError(&HTTPError{StatusCode: http.StatusInternalServerError})
	if cb.Allow() {
		t.Fatal("expected breaker re-opened after half-open probe failure")
	}
	// Default cooldown is 30s.
	now = now.Add(30 * time.Second)
	if !cb.Allow() {
		t.Fatal("expected half-open probe allowed after default 30s cooldown")
	}
	cb.RecordSuccess()
	if !cb.Allow() {
		t.Fatal("expected breaker closed after probe success")
	}

	// 2 consecutive 429s open breaker.
	cb.RecordError(&HTTPError{StatusCode: http.StatusTooManyRequests})
	if !cb.Allow() {
		t.Fatal("expected breaker still closed after 1st 429")
	}
	cb.RecordError(&HTTPError{StatusCode: http.StatusTooManyRequests})
	if cb.Allow() {
		t.Fatal("expected breaker open after 2 consecutive 429s")
	}
}

func TestStructuredLicenseParsingFailClosed(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"allowed_structured", `{"license":{"forbid_limitless":false,"forbid_other":false}}`, true},
		{"forbid_limitless_true", `{"license":{"forbid_limitless":true,"forbid_other":false}}`, false},
		{"forbid_other_true", `{"license":{"forbid_limitless":false,"forbid_other":true}}`, false},
		{"missing_forbid_other", `{"license":{"forbid_limitless":false}}`, false},
		{"missing_forbid_limitless", `{"license":{"forbid_other":false}}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var entry LicenseEntry
			if err := json.Unmarshal([]byte(tc.raw), &entry); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			tr := Translation{Copyright: Copyright{Licenses: []LicenseEntry{entry}}}
			if got := tr.AllLicensesAllowed(); got != tc.want {
				t.Fatalf("AllLicensesAllowed() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFetchBibleSourceAndMetaCache(t *testing.T) {
	const manifestJSON = `{
		"translations": {
			"eng_bsb": {
				"name": {"english": "Berean Standard Bible", "english_abbrev": "BSB"},
				"year": 2023,
				"copyright": {"licenses": [{"license": "public"}]},
				"books_ot": ["gen"],
				"books_nt": ["3jn"]
			},
			"eng_net": {
				"name": {"english": "NET Bible", "english_abbrev": "NET"},
				"year": 2019,
				"copyright": {"licenses": [{"license": {"forbid_limitless": false, "forbid_other": false}}]},
				"books_ot": ["gen"],
				"books_nt": []
			},
			"eng_blocked": {
				"name": {"english": "Blocked", "english_abbrev": "BLK"},
				"year": 2020,
				"copyright": {"licenses": [{"license": {"forbid_limitless": false}}]},
				"books_ot": ["gen"],
				"books_nt": []
			}
		},
		"languages": {"eng": {"english": "English", "local": "English"}}
	}`
	const validUSX = `<?xml version="1.0"?><usx version="3.0"><chapter number="1" style="c"/><para style="p"><verse number="1" style="v"/>In the beginning.</para></usx>`

	var manifestReqs atomic.Int32
	var bookReqs atomic.Int32
	var failManifest atomic.Bool
	var serveBadXML atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bibles/manifest.json":
			manifestReqs.Add(1)
			if failManifest.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("ETag", `"m1"`)
			_, _ = w.Write([]byte(manifestJSON))
		case "/bibles/eng_bsb/usx/gen.usx":
			bookReqs.Add(1)
			if serveBadXML.Load() {
				_, _ = w.Write([]byte(`<usx><broken`))
				return
			}
			_, _ = w.Write([]byte(validUSX))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	contentCache, err := cache.NewDiskLRU(filepath.Join(dir, "content"), 1024*1024, 100)
	if err != nil {
		t.Fatalf("content cache: %v", err)
	}
	metaCache, err := cache.NewDiskLRU(filepath.Join(dir, "metadata"), 1024*1024, 100)
	if err != nil {
		t.Fatalf("meta cache: %v", err)
	}

	now := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	c := NewClient(srv.URL, contentCache)
	c.now = func() time.Time { return now }
	c.SetMetaCache(metaCache)

	assertManifestAndBooks(t, c, &now, &failManifest)
	assertContentNegCacheAndBadXML(t, c, &bookReqs, &serveBadXML)
}

func assertManifestAndBooks(t *testing.T, c *Client, now *time.Time, failManifest *atomic.Bool) {
	t.Helper()
	cat, err := c.Manifest(context.Background())
	if err != nil {
		t.Fatalf("Manifest: %v", err)
	}
	if len(cat.Translations) != 2 {
		t.Fatalf("expected 2 allowed translations (eng_bsb, eng_net), got %d", len(cat.Translations))
	}
	if _, ok := cat.Translations["eng_blocked"]; ok {
		t.Fatal("eng_blocked with missing forbid_other should be excluded")
	}
	books, err := c.Books(context.Background(), "eng_bsb")
	if err != nil || len(books) != 2 || books[0].ChapterCount != 0 {
		t.Fatalf("unexpected Books(): %+v err=%v", books, err)
	}
	*now = now.Add(manifestTTL + time.Second)
	failManifest.Store(true)
	if cat2, err := c.Manifest(context.Background()); err != nil || len(cat2.Translations) != 2 {
		t.Fatalf("expected stale manifest fallback, got len=%d err=%v", len(cat2.Translations), err)
	}
	failManifest.Store(false)
}

func assertContentNegCacheAndBadXML(t *testing.T, c *Client, bookReqs *atomic.Int32, serveBadXML *atomic.Bool) {
	t.Helper()
	doc, err := c.AssembleChapter(context.Background(), ChapterRequest{
		UpstreamID: "eng_bsb",
		PluginID:   "bible",
		UnitID:     "u1",
		Language:   "en",
		Title:      "Genesis 1",
		Ref:        usx.PassageRef{Book: "GEN", Chapter: 1},
	})
	if err != nil || len(doc.Blocks) == 0 {
		t.Fatalf("AssembleChapter failed: doc=%+v err=%v", doc, err)
	}
	if _, err := c.GetBookUSX("eng_bsb", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	reqsBefore := bookReqs.Load()
	if _, err := c.GetBookUSX("eng_bsb", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected cached ErrNotFound, got %v", err)
	}
	if bookReqs.Load() != reqsBefore {
		t.Fatal("expected negative cache to suppress repeat 404 fetch")
	}
	c.EvictBook("eng_bsb", "gen")
	serveBadXML.Store(true)
	if _, err := c.GetBookUSX("eng_bsb", "gen"); !errors.Is(err, ErrMalformedContent) {
		t.Fatalf("expected ErrMalformedContent on bad XML, got %v", err)
	}
	if _, ok := c.GetCachedBookUSX("eng_bsb", "gen"); ok {
		t.Fatal("malformed XML should not be written to disk cache")
	}
}

func TestFetchBibleAssemblePassagesAndMetaEnvelope304(t *testing.T) {
	const manifestJSON = `{
		"translations": {
			"eng_bsb": {
				"name": {"english": "Berean Standard Bible", "english_abbrev": "BSB"},
				"year": 2023,
				"copyright": {"licenses": [{"license": "public"}]},
				"books_ot": ["gen"],
				"books_nt": []
			}
		},
		"languages": {"eng": {"english": "English", "local": "English"}}
	}`
	const genUSX = `<?xml version="1.0"?><usx version="3.0"><chapter number="1" style="c"/><para style="p"><verse number="1" style="v"/>In the beginning.<verse number="2" style="v"/>And the earth.</para></usx>`

	var manifestReqs atomic.Int32
	var bookReqs atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bibles/manifest.json":
			manifestReqs.Add(1)
			if r.Header.Get("If-None-Match") == `"m1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"m1"`)
			_, _ = w.Write([]byte(manifestJSON))
		case "/bibles/eng_bsb/usx/gen.usx":
			bookReqs.Add(1)
			_, _ = w.Write([]byte(genUSX))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	contentCache, err := cache.NewDiskLRU(filepath.Join(dir, "content"), 1024*1024, 100)
	if err != nil {
		t.Fatalf("content cache: %v", err)
	}
	metaCache, err := cache.NewDiskLRU(filepath.Join(dir, "metadata"), 1024*1024, 100)
	if err != nil {
		t.Fatalf("meta cache: %v", err)
	}

	now := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	assertMetaWarmHitAnd304(t, srv.URL, contentCache, metaCache, &now, &manifestReqs)
	assertAssemblePassagesDedup(t, srv.URL, contentCache, &bookReqs)
}

func assertMetaWarmHitAnd304(t *testing.T, baseURL string, contentCache, metaCache *cache.DiskLRU, now *time.Time, manifestReqs *atomic.Int32) {
	t.Helper()
	c1 := NewClient(baseURL, contentCache)
	c1.now = func() time.Time { return *now }
	c1.SetMetaCache(metaCache)
	if _, err := c1.Manifest(context.Background()); err != nil {
		t.Fatalf("initial Manifest: %v", err)
	}
	c2 := NewClient(baseURL, contentCache)
	c2.now = func() time.Time { return *now }
	c2.SetMetaCache(metaCache)
	if cat, err := c2.Manifest(context.Background()); err != nil || len(cat.Translations) != 1 {
		t.Fatalf("warm envelope hit failed: cat=%+v err=%v", cat, err)
	}
	if manifestReqs.Load() != 1 {
		t.Fatalf("expected 1 manifest request after warm restart, got %d", manifestReqs.Load())
	}
	*now = now.Add(manifestTTL + time.Second)
	if cat, err := c2.Manifest(context.Background()); err != nil || len(cat.Translations) != 1 {
		t.Fatalf("304 envelope refresh failed: cat=%+v err=%v", cat, err)
	}
	if manifestReqs.Load() != 2 {
		t.Fatalf("expected 2 manifest requests after TTL 304 refresh, got %d", manifestReqs.Load())
	}
}

func assertAssemblePassagesDedup(t *testing.T, baseURL string, contentCache *cache.DiskLRU, bookReqs *atomic.Int32) {
	t.Helper()
	c := NewClient(baseURL, contentCache)
	doc, err := c.AssemblePassages(context.Background(), PassagesRequest{
		UpstreamID: "eng_bsb",
		PluginID:   "bible",
		UnitID:     "u-multi",
		Language:   "en",
		Title:      "Gen 1:1-2",
		Refs: []usx.PassageRef{
			{Book: "GEN", Chapter: 1, VerseFrom: 1, VerseTo: 1},
			{Book: "gen", Chapter: 1, VerseFrom: 2, VerseTo: 2},
		},
	})
	if err != nil || len(doc.Blocks) < 2 {
		t.Fatalf("AssemblePassages failed: doc=%+v err=%v", doc, err)
	}
	if bookReqs.Load() != 1 {
		t.Fatalf("expected 1 deduplicated book fetch, got %d", bookReqs.Load())
	}
}
