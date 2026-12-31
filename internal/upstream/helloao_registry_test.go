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

func TestHelloAOLicenseParsing(t *testing.T) {
	cases := []struct {
		name        string
		raw         string
		wantAllowed bool
		wantNull    bool
	}{
		{"public_domain", `{"publicDomain":true}`, true, false},
		{"non_pd_copyleft_true", `{"publicDomain":false,"attribution":"required","commercialUse":"not-allowed","derivatives":"not-allowed","copyleft":true}`, true, false},
		{"non_pd_copyleft_false", `{"publicDomain":false,"attribution":"not-required","commercialUse":"allowed","derivatives":"allowed","copyleft":false}`, true, false},
		{"null_license", `null`, false, true},
		{"missing_copyleft", `{"publicDomain":false,"attribution":"required","commercialUse":"allowed","derivatives":"allowed"}`, false, false},
		{"unknown_enum", `{"publicDomain":false,"attribution":"maybe","commercialUse":"allowed","derivatives":"allowed","copyleft":false}`, false, false},
		{"malformed_json", `{bad`, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			allowed, isNull := isAllowedHelloAOLicense(json.RawMessage(tc.raw))
			if allowed != tc.wantAllowed || isNull != tc.wantNull {
				t.Fatalf("got (allowed=%v, isNull=%v), want (%v, %v)", allowed, isNull, tc.wantAllowed, tc.wantNull)
			}
		})
	}
}

func newTestHelloAOServer(t *testing.T, bookReqs, chapReqs *atomic.Int32, failChap, badChap *atomic.Bool) *httptest.Server {
	t.Helper()
	const translationsJSON = `{
		"translations": [
			{
				"id": "BSB",
				"name": "Berean Standard Bible",
				"englishName": "Berean Standard Bible",
				"shortName": "BSB",
				"language": "eng",
				"textDirection": "ltr",
				"website": "https://helloao.org",
				"license": {"publicDomain": true, "attribution": "not-required", "commercialUse": "allowed", "derivatives": "allowed", "copyleft": false}
			},
			{
				"id": "dan_det",
				"name": "Danish Bible",
				"englishName": "Danish Bible",
				"shortName": "DET",
				"language": "dan",
				"textDirection": "ltr",
				"license": null
			}
		]
	}`
	const booksJSON = `{"books": [{"id": "GEN", "numberOfChapters": 50}, {"id": "WIS", "numberOfChapters": 19}]}`
	const chapJSON = `{"chapter": {"number": 1, "content": [{"type": "verse", "number": 1, "content": ["In the beginning."]}]}}`

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/available_translations.json":
			_, _ = w.Write([]byte(translationsJSON))
		case "/api/BSB/books.json":
			bookReqs.Add(1)
			_, _ = w.Write([]byte(booksJSON))
		case "/api/BSB/GEN/1.json":
			chapReqs.Add(1)
			if failChap.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if badChap.Load() {
				_, _ = w.Write([]byte(`{bad`))
				return
			}
			_, _ = w.Write([]byte(chapJSON))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestHelloAOClientOperations(t *testing.T) {
	var bookReqs, chapReqs atomic.Int32
	var failChap, badChap atomic.Bool
	srv := newTestHelloAOServer(t, &bookReqs, &chapReqs, &failChap, &badChap)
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
	hc := NewHelloAOClient(srv.URL, contentCache, metaCache)

	cat, err := hc.Manifest(context.Background())
	if err != nil {
		t.Fatalf("Manifest: %v", err)
	}
	if len(cat.Translations) != 1 || len(cat.LicenseNull) != 1 {
		t.Fatalf("expected 1 allowed and 1 null-license entry, got %d / %d", len(cat.Translations), len(cat.LicenseNull))
	}
	if bookReqs.Load() != 0 || chapReqs.Load() != 0 {
		t.Fatal("Manifest must not fetch books or chapters")
	}

	books, err := hc.Books(context.Background(), "BSB")
	if err != nil || len(books) != 2 || books[1].Code != "wis" || books[1].ChapterCount != 19 {
		t.Fatalf("unexpected Books(): %+v err=%v", books, err)
	}

	doc, err := hc.AssembleChapter(context.Background(), ChapterRequest{
		UpstreamID: "BSB", PluginID: "bible", UnitID: "u1", Language: "en", Title: "Gen 1",
		Ref: usx.PassageRef{Book: "gen", Chapter: 1},
	})
	if err != nil || len(doc.Blocks) == 0 {
		t.Fatalf("AssembleChapter failed: doc=%+v err=%v", doc, err)
	}
	pdoc, err := hc.AssemblePassages(context.Background(), PassagesRequest{
		UpstreamID: "BSB", PluginID: "bible", UnitID: "u1p", Language: "en", Title: "Gen 1",
		Refs: []usx.PassageRef{{Book: "gen", Chapter: 1}, {Book: "GEN", Chapter: 1}},
	})
	if err != nil || len(pdoc.Blocks) == 0 {
		t.Fatalf("AssemblePassages happy path failed: doc=%+v err=%v", pdoc, err)
	}

	// Direct 404 in AssemblePassages maps to usx.ErrChapterNotFound.
	if _, err := hc.AssemblePassages(context.Background(), PassagesRequest{
		UpstreamID: "BSB", PluginID: "bible", UnitID: "u2", Language: "en", Title: "Missing",
		Refs: []usx.PassageRef{{Book: "ZZZ", Chapter: 99}},
	}); !errors.Is(err, usx.ErrChapterNotFound) {
		t.Fatalf("expected usx.ErrChapterNotFound, got %v", err)
	}

	// Bad JSON is rejected before caching.
	hc.evictChapter("BSB", "GEN", 1)
	badChap.Store(true)
	if _, err := hc.GetChapterJSON("BSB", "GEN", 1); !errors.Is(err, ErrMalformedContent) {
		t.Fatalf("expected ErrMalformedContent, got %v", err)
	}
	badChap.Store(false)
}

type fakeSource struct {
	id       string
	manifest SourceCatalog
	manErr   error
	books    []BookInfo
	bookErr  error
	doc      *usx.Document
	docErr   error
}

func (f *fakeSource) ID() string                                        { return f.id }
func (f *fakeSource) Manifest(_ context.Context) (SourceCatalog, error) { return f.manifest, f.manErr }
func (f *fakeSource) Books(_ context.Context, _ string) ([]BookInfo, error) {
	return f.books, f.bookErr
}
func (f *fakeSource) AssembleChapter(_ context.Context, _ ChapterRequest) (*usx.Document, error) {
	return f.doc, f.docErr
}
func (f *fakeSource) AssemblePassages(_ context.Context, _ PassagesRequest) (*usx.Document, error) {
	return f.doc, f.docErr
}

func TestRegistryMergeRescueAndFallback(t *testing.T) {
	helloDoc := &usx.Document{UnitID: "from-helloao"}
	fetchDoc := &usx.Document{UnitID: "from-fetch"}

	hello := &fakeSource{
		id: "helloao",
		manifest: SourceCatalog{
			SourceID: "helloao",
			Translations: map[string]CatalogTranslation{
				"BSB": {UpstreamID: "BSB", Language: "eng"},
			},
			LicenseNull: map[string]CatalogTranslation{
				"dan_det": {UpstreamID: "dan_det", Language: "dan"},
			},
		},
		books:  []BookInfo{{Code: "gen", ChapterCount: 50}, {Code: "wis", ChapterCount: 19}},
		docErr: ErrUnavailable,
	}
	fetch := &fakeSource{
		id: "fetchbible",
		manifest: SourceCatalog{
			SourceID: "fetchbible",
			Translations: map[string]CatalogTranslation{
				"eng_bsb": {UpstreamID: "eng_bsb", Language: "eng", Year: 2023, Tags: []string{"modern"}},
				"dan_det": {UpstreamID: "dan_det", Language: "dan", Year: 2005},
			},
			Languages: map[string]Language{"eng": {English: "English"}},
		},
		books: []BookInfo{{Code: "gen", ChapterCount: 0}},
		doc:   fetchDoc,
	}

	reg := NewRegistry(hello, fetch)
	entry, ok, err := reg.LookupTranslation(context.Background(), "eng_bsb")
	if err != nil || !ok {
		t.Fatalf("LookupTranslation eng_bsb: ok=%v err=%v", ok, err)
	}
	if entry.Meta.Year != 2023 || len(entry.Meta.Tags) != 1 || len(entry.Candidates) != 2 {
		t.Fatalf("expected merged Year/Tags and 2 candidates, got %+v", entry)
	}

	// LicenseNull helloao entry rescued with helloao kept as primary candidate.
	dan, ok, err := reg.LookupTranslation(context.Background(), "dan_det")
	if err != nil || !ok || len(dan.Candidates) != 2 || dan.Candidates[0].Source.ID() != "helloao" {
		t.Fatalf("expected rescued dan_det with helloao primary, got %+v err=%v", dan, err)
	}

	// Transient primary error falls back to secondary source.
	doc, err := reg.AssembleChapter(context.Background(), "eng_bsb", ChapterRequest{Ref: usx.PassageRef{Book: "GEN", Chapter: 1}})
	if err != nil || doc.UnitID != "from-fetch" {
		t.Fatalf("expected fallback doc from fetchbible, got %+v err=%v", doc, err)
	}

	// Fallback 404 after transient primary error maps to ErrUnavailable (HTTP 503).
	fetch.docErr = ErrNotFound
	if _, err := reg.AssembleChapter(context.Background(), "eng_bsb", ChapterRequest{Ref: usx.PassageRef{Book: "WIS", Chapter: 1}}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable on fallback 404, got %v", err)
	}

	// Primary non-transient 404 does NOT fall back.
	hello.docErr = ErrNotFound
	fetch.docErr = nil
	if _, err := reg.AssembleChapter(context.Background(), "eng_bsb", ChapterRequest{Ref: usx.PassageRef{Book: "ZZZ", Chapter: 1}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected direct ErrNotFound without fallback, got %v", err)
	}

	// Primary succeeds when healthy.
	hello.docErr = nil
	hello.doc = helloDoc
	if doc, err := reg.AssembleChapter(context.Background(), "eng_bsb", ChapterRequest{}); err != nil || doc.UnitID != "from-helloao" {
		t.Fatalf("expected primary doc from helloao, got %+v err=%v", doc, err)
	}
}

func TestRegistryPartialOutageAndAliasStability(t *testing.T) {
	now := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	_ = now

	hello := &fakeSource{
		id: "helloao",
		manifest: SourceCatalog{
			SourceID:     "helloao",
			Translations: map[string]CatalogTranslation{"BSB": {UpstreamID: "BSB", Language: "eng"}},
		},
		bookErr: ErrUnavailable,
	}
	fetch := &fakeSource{
		id:     "fetchbible",
		manErr: ErrUnavailable,
	}
	reg := NewRegistry(hello, fetch)

	// Unconditional alias works even when fetch.bible is down.
	entry, ok, err := reg.LookupTranslation(context.Background(), "eng_bsb")
	if err != nil || !ok || entry.CanonicalID != "eng_bsb" {
		t.Fatalf("expected canonical eng_bsb during fetch.bible outage, got %+v ok=%v err=%v", entry, ok, err)
	}

	// Both sources failing returns ErrUnavailable.
	hello.manErr = ErrUnavailable
	if _, err := reg.ListTranslations(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable when all sources fail, got %v", err)
	}
}

func TestRegistryLanguagesBooksAndPassages(t *testing.T) {
	hello := &fakeSource{
		id: "helloao",
		manifest: SourceCatalog{
			SourceID:     "helloao",
			Translations: map[string]CatalogTranslation{"BSB": {UpstreamID: "BSB", Language: "eng"}},
		},
		bookErr: ErrUnavailable,
		doc:     &usx.Document{UnitID: "from-helloao"},
	}
	fetch := &fakeSource{
		id: "fetchbible",
		manifest: SourceCatalog{
			SourceID:     "fetchbible",
			Translations: map[string]CatalogTranslation{"eng_bsb": {UpstreamID: "eng_bsb", Language: "eng"}},
			Languages:    map[string]Language{"eng": {English: "English"}},
			Lang2to3:     map[string]string{"en": "eng"},
		},
		books: []BookInfo{{Code: "gen", ChapterCount: 0}},
	}
	reg := NewRegistry(hello, fetch)

	list, err := reg.ListTranslations(context.Background())
	if err != nil || len(list) != 1 {
		t.Fatalf("ListTranslations: len=%d err=%v", len(list), err)
	}
	langs, l2t3, err := reg.Languages(context.Background())
	if err != nil || langs["eng"].English != "English" || l2t3["en"] != "eng" {
		t.Fatalf("Languages: langs=%+v l2t3=%+v err=%v", langs, l2t3, err)
	}
	books, err := reg.Books(context.Background(), "eng_bsb")
	if err != nil || len(books) != 1 || books[0].Code != "gen" {
		t.Fatalf("Books fallback: books=%+v err=%v", books, err)
	}
	doc, err := reg.AssemblePassages(context.Background(), "eng_bsb", PassagesRequest{Refs: []usx.PassageRef{{Book: "GEN", Chapter: 1}}})
	if err != nil || doc.UnitID != "from-helloao" {
		t.Fatalf("AssemblePassages: doc=%+v err=%v", doc, err)
	}
}
