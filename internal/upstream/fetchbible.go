// Package upstream fetches and caches catalog manifests, books lists, and
// scripture content from upstream Bible providers with ETag revalidation,
// bounded timeouts, negative caching, circuit breaking, and singleflight.
package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/LongMorse/LongMorse-Bible/internal/cache"
	"github.com/LongMorse/LongMorse-Bible/internal/config"
	"github.com/LongMorse/LongMorse-Bible/internal/usx"
)

const (
	userAgent        = "LongMorse-Bible/0.1 (+https://github.com/LongMorse/LongMorse-Bible)"
	manifestTTL      = 24 * time.Hour
	manifestTimeout  = 10 * time.Second
	bookTimeout      = 30 * time.Second
	maxManifestBytes = 8 * 1024 * 1024
	maxBookBytes     = 16 * 1024 * 1024
)

// Manifest models the subset of https://v1.fetch.bible/bibles/manifest.json used by LongMorse-Bible.
type Manifest struct {
	Translations map[string]Translation `json:"translations"`
	Languages    map[string]Language    `json:"languages"`
	Lang2to3     map[string]string      `json:"language2to3"`
}

// Language describes a language entry in fetch.bible's manifest.
type Language struct {
	Local     string `json:"local"`
	English   string `json:"english"`
	Direction string `json:"direction"`
}

// Translation describes one Bible translation entry in fetch.bible's manifest.
type Translation struct {
	Name      TransName `json:"name"`
	Year      int       `json:"year"`
	Direction string    `json:"direction"`
	Copyright Copyright `json:"copyright"`
	Tags      []string  `json:"tags"`
	BooksOT   BookList  `json:"books_ot"`
	BooksNT   BookList  `json:"books_nt"`
}

// TransName holds localized and English names/abbreviations.
type TransName struct {
	Local         string `json:"local"`
	LocalAbbrev   string `json:"local_abbrev"`
	English       string `json:"english"`
	EnglishAbbrev string `json:"english_abbrev"`
}

// Copyright holds license entries and attribution text/URL.
type Copyright struct {
	Licenses       []LicenseEntry `json:"licenses"`
	Attribution    string         `json:"attribution"`
	AttributionURL string         `json:"attribution_url"`
}

// LicenseEntry identifies one license in a translation's copyright metadata.
// In fetch.bible's manifest, `license` is either a known string ID (e.g. "cc-by-sa")
// or a structured restriction object with forbid_limitless / forbid_other flags.
type LicenseEntry struct {
	License             string `json:"license"`
	URL                 string `json:"url"`
	StructuredAllowed   bool   `json:"-"`
	HasStructuredObject bool   `json:"-"`
}

type fetchBibleStructuredLicense struct {
	ForbidLimitless *bool `json:"forbid_limitless"`
	ForbidOther     *bool `json:"forbid_other"`
}

// UnmarshalJSON parses a LicenseEntry while validating structured license objects fail-closed.
func (l *LicenseEntry) UnmarshalJSON(data []byte) error {
	var raw struct {
		License json.RawMessage `json:"license"`
		URL     string          `json:"url"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	l.URL = raw.URL
	var id string
	if err := json.Unmarshal(raw.License, &id); err == nil {
		l.License = id
		return nil
	}
	var obj fetchBibleStructuredLicense
	if err := json.Unmarshal(raw.License, &obj); err == nil {
		l.HasStructuredObject = true
		l.StructuredAllowed = obj.ForbidLimitless != nil && !*obj.ForbidLimitless && obj.ForbidOther != nil && !*obj.ForbidOther
	}
	return nil
}

// LicenseIDs returns the slice of license ID strings declared for this translation.
func (t Translation) LicenseIDs() []string {
	out := make([]string, 0, len(t.Copyright.Licenses))
	for _, l := range t.Copyright.Licenses {
		out = append(out, l.License)
	}
	return out
}

// AllLicensesAllowed reports whether every license entry on t is allowed by policy.
func (t Translation) AllLicensesAllowed() bool {
	if len(t.Copyright.Licenses) == 0 {
		return false
	}
	for _, l := range t.Copyright.Licenses {
		if l.HasStructuredObject {
			if !l.StructuredAllowed {
				return false
			}
			continue
		}
		if !config.AllLicensesAllowed([]string{l.License}) {
			return false
		}
	}
	return true
}

// DisplayName returns the preferred display name for uiLang.
func (t Translation) DisplayName(uiLang string) string {
	if uiLang != "en" && strings.TrimSpace(t.Name.Local) != "" {
		return strings.TrimSpace(t.Name.Local)
	}
	if strings.TrimSpace(t.Name.English) != "" {
		return strings.TrimSpace(t.Name.English)
	}
	return strings.TrimSpace(t.Name.Local)
}

// Abbrev returns the preferred abbreviation for uiLang.
func (t Translation) Abbrev(uiLang string) string {
	if uiLang != "en" && strings.TrimSpace(t.Name.LocalAbbrev) != "" {
		return strings.TrimSpace(t.Name.LocalAbbrev)
	}
	if strings.TrimSpace(t.Name.EnglishAbbrev) != "" {
		return strings.TrimSpace(t.Name.EnglishAbbrev)
	}
	return strings.TrimSpace(t.Name.LocalAbbrev)
}

// BookList handles fetch.bible's books_ot/books_nt fields, which are either a
// JSON array of 3-letter codes or boolean `true` (all canonical books in that testament).
type BookList struct {
	All   bool
	Books []string
}

// UnmarshalJSON parses either a boolean or a string slice.
func (b *BookList) UnmarshalJSON(data []byte) error {
	var flag bool
	if err := json.Unmarshal(data, &flag); err == nil {
		b.All = flag
		b.Books = nil
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		return fmt.Errorf("invalid books list: %w", err)
	}
	b.All = false
	b.Books = list
	return nil
}

// DefaultOTBooks and DefaultNTBooks are used when books_ot/books_nt is `true`.
var DefaultOTBooks = []string{
	"gen", "exo", "lev", "num", "deu", "jos", "jdg", "rut",
	"1sa", "2sa", "1ki", "2ki", "1ch", "2ch", "ezr", "neh", "est",
	"job", "psa", "pro", "ecc", "sng",
	"isa", "jer", "lam", "ezk", "dan",
	"hos", "jol", "amo", "oba", "jon", "mic", "nam", "hab", "zep", "hag", "zec", "mal",
}

// DefaultNTBooks lists the 27 NT books used when books_nt is `true`.
var DefaultNTBooks = []string{
	"mat", "mrk", "luk", "jhn", "act",
	"rom", "1co", "2co", "gal", "eph", "php", "col",
	"1th", "2th", "1ti", "2ti", "tit", "phm",
	"heb", "jas", "1pe", "2pe", "1jn", "2jn", "3jn", "jud", "rev",
}

// AvailableBooks returns all lowercase 3-letter book codes offered by t.
func (t Translation) AvailableBooks() []string {
	var out []string
	if t.BooksOT.All {
		out = append(out, DefaultOTBooks...)
	} else {
		out = append(out, t.BooksOT.Books...)
	}
	if t.BooksNT.All {
		out = append(out, DefaultNTBooks...)
	} else {
		out = append(out, t.BooksNT.Books...)
	}
	return out
}

// Client fetches and caches fetch.bible manifest and USX 3.0 book XML.
type Client struct {
	baseURL string
	http    *http.Client
	books   *cache.DiskLRU
	meta    *metaFetcher
	neg     *negativeCache
	breaker *circuitBreaker
	flight  cache.Group
	now     func() time.Time

	mu           sync.RWMutex
	manifest     *Manifest
	manifestETag string
	manifestAt   time.Time
}

// NewClient constructs an upstream fetch.bible Client.
func NewClient(baseURL string, bookCache *cache.DiskLRU) *Client {
	now := time.Now
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http: &http.Client{
			Timeout: bookTimeout,
		},
		books:   bookCache,
		neg:     newNegativeCache(negativeCacheTTL, negativeCacheMaxEntries, now),
		breaker: newCircuitBreaker(now),
		now:     now,
	}
}

// SetMetaCache enables persistent DiskLRU metadata-envelope caching for manifest.json.
func (c *Client) SetMetaCache(metaCache *cache.DiskLRU) {
	c.meta = &metaFetcher{
		sourceID: c.ID(),
		http:     c.http,
		meta:     metaCache,
		ttl:      manifestTTL,
		timeout:  manifestTimeout,
		maxBytes: maxManifestBytes,
		now:      c.now,
		breaker:  c.breaker,
	}
}

// ID returns the source identifier for fetch.bible.
func (c *Client) ID() string {
	return "fetchbible"
}

// Manifest implements Source by returning fetch.bible's license-filtered catalog.
func (c *Client) Manifest(ctx context.Context) (SourceCatalog, error) {
	m, err := c.GetManifest(ctx)
	if err != nil {
		return SourceCatalog{}, err
	}
	translations := make(map[string]CatalogTranslation, len(m.Translations))
	for id, tr := range m.Translations {
		lang := id
		if idx := strings.IndexByte(id, '_'); idx > 0 {
			lang = id[:idx]
		}
		translations[id] = CatalogTranslation{
			UpstreamID: id,
			Language:   lang,
			Name:       tr.Name,
			Year:       tr.Year,
			Direction:  tr.Direction,
			Copyright:  tr.Copyright,
			Tags:       tr.Tags,
			Books:      tr.AvailableBooks(),
		}
	}
	return SourceCatalog{
		SourceID:     c.ID(),
		Translations: translations,
		Languages:    m.Languages,
		Lang2to3:     m.Lang2to3,
	}, nil
}

// Books implements Source by listing available books from fetch.bible's manifest.
// ChapterCount is 0 because fetch.bible's manifest does not include chapter counts.
func (c *Client) Books(ctx context.Context, upstreamID string) ([]BookInfo, error) {
	m, err := c.GetManifest(ctx)
	if err != nil {
		return nil, err
	}
	tr, ok := m.Translations[upstreamID]
	if !ok {
		return nil, ErrNotFound
	}
	codes := tr.AvailableBooks()
	out := make([]BookInfo, 0, len(codes))
	for _, code := range codes {
		out = append(out, BookInfo{Code: strings.ToLower(code), ChapterCount: 0})
	}
	return out, nil
}

// AssembleChapter implements Source for a single chapter from fetch.bible USX 3.0 XML.
func (c *Client) AssembleChapter(_ context.Context, req ChapterRequest) (*usx.Document, error) {
	book := strings.ToLower(req.Ref.Book)
	data, err := c.GetBookUSX(req.UpstreamID, book)
	if err != nil {
		return nil, err
	}
	doc, err := usx.AssembleChapter(req.PluginID, req.UnitID, req.Language, req.Title, data, req.Ref, req.Options)
	if errors.Is(err, usx.ErrMalformedXML) {
		c.EvictBook(req.UpstreamID, book)
		return nil, fmt.Errorf("%w: %v", ErrMalformedContent, err)
	}
	return doc, err
}

// AssemblePassages implements Source for multi-passage assembly from fetch.bible USX 3.0 XML.
func (c *Client) AssemblePassages(_ context.Context, req PassagesRequest) (*usx.Document, error) {
	books := make(map[string][]byte)
	for _, ref := range req.Refs {
		code := strings.ToLower(ref.Book)
		if _, ok := books[code]; ok {
			continue
		}
		data, err := c.GetBookUSX(req.UpstreamID, code)
		if err != nil {
			return nil, err
		}
		books[code] = data
	}
	normRefs := make([]usx.PassageRef, len(req.Refs))
	for i, r := range req.Refs {
		r.Book = strings.ToLower(r.Book)
		normRefs[i] = r
	}
	doc, err := usx.AssemblePassages(req.PluginID, req.UnitID, req.Language, req.Title, books, normRefs, req.Options)
	if errors.Is(err, usx.ErrMalformedXML) {
		for code := range books {
			c.EvictBook(req.UpstreamID, code)
		}
		return nil, fmt.Errorf("%w: %v", ErrMalformedContent, err)
	}
	return doc, err
}

// GetManifest returns the cached manifest, refreshing via ETag after manifestTTL.
// On transient upstream errors it falls back to the last-known-good manifest.
func (c *Client) GetManifest(ctx context.Context) (*Manifest, error) {
	_ = ctx
	c.mu.RLock()
	m, at := c.manifest, c.manifestAt
	c.mu.RUnlock()

	if m != nil && c.now().Sub(at) < manifestTTL {
		return m, nil
	}

	if c.meta != nil {
		return c.getManifestViaMeta()
	}

	_, err := c.flight.Do("manifest", func() ([]byte, error) {
		return nil, c.refreshManifest()
	})

	c.mu.RLock()
	out := c.manifest
	c.mu.RUnlock()
	if err != nil {
		if out != nil {
			log.Printf("upstream manifest refresh failed (serving stale cache): %v", err)
			return out, nil
		}
		return nil, err
	}
	if out == nil {
		return nil, fmt.Errorf("%w: empty manifest", ErrUnavailable)
	}
	return out, nil
}

func (c *Client) getManifestViaMeta() (*Manifest, error) {
	raw, err := c.meta.get("meta:fetchbible:manifest", c.baseURL+"/bibles/manifest.json")
	if err != nil {
		return nil, err
	}
	var parsed Manifest
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("%w: parse manifest.json: %v", ErrMalformedContent, err)
	}
	filtered := filterAllowedManifest(&parsed)
	c.mu.Lock()
	c.manifest = filtered
	c.manifestAt = c.now()
	c.mu.Unlock()
	return filtered, nil
}

func (c *Client) refreshManifest() error {
	c.mu.RLock()
	cur, curETag, curAt := c.manifest, c.manifestETag, c.manifestAt
	c.mu.RUnlock()
	if cur != nil && c.now().Sub(curAt) < manifestTTL {
		return nil
	}
	if cur == nil {
		curETag = ""
	}
	if c.breaker != nil && !c.breaker.Allow() {
		return fmt.Errorf("%w: circuit open for %s", ErrUnavailable, c.ID())
	}
	raw, newETag, err := doDetachedGET(c.http, manifestTimeout, c.baseURL+"/bibles/manifest.json", curETag, maxManifestBytes)
	if err != nil {
		if c.breaker != nil {
			c.breaker.RecordError(err)
		}
		return err
	}
	if c.breaker != nil {
		c.breaker.RecordSuccess()
	}
	if raw == nil {
		if cur == nil {
			return fmt.Errorf("%w: unexpected 304 without cached manifest", ErrUnavailable)
		}
		c.mu.Lock()
		c.manifestAt = c.now()
		c.mu.Unlock()
		return nil
	}
	var parsed Manifest
	if err := json.Unmarshal(raw, &parsed); err != nil {
		log.Printf("upstream manifest parse error: %v", err)
		return fmt.Errorf("%w: parse manifest.json: %v", ErrMalformedContent, err)
	}
	filtered := filterAllowedManifest(&parsed)
	c.mu.Lock()
	c.manifest = filtered
	c.manifestETag = newETag
	c.manifestAt = c.now()
	c.mu.Unlock()
	return nil
}

func filterAllowedManifest(m *Manifest) *Manifest {
	allowed := make(map[string]Translation, len(m.Translations))
	for id, tr := range m.Translations {
		if tr.AllLicensesAllowed() {
			allowed[id] = tr
		}
	}
	return &Manifest{
		Translations: allowed,
		Languages:    m.Languages,
		Lang2to3:     m.Lang2to3,
	}
}

// GetCachedBookUSX returns the cached USX 3.0 XML bytes for (translationID, bookCode)
// without making any network request.
func (c *Client) GetCachedBookUSX(translationID, bookCode string) ([]byte, bool) {
	if c.books == nil {
		return nil, false
	}
	return c.books.Get("usx:" + translationID + ":" + bookCode)
}

// GetBookUSX returns the raw USX 3.0 XML bytes for (translationID, bookCode),
// using the bounded LRU disk cache, negative cache, circuit breaker, and singleflight.
func (c *Client) GetBookUSX(translationID, bookCode string) ([]byte, error) {
	key := "usx:" + translationID + ":" + bookCode
	if data, ok := c.GetCachedBookUSX(translationID, bookCode); ok {
		return data, nil
	}
	negKey := c.ID() + ":/bibles/" + translationID + "/usx/" + bookCode + ".usx"
	if c.neg != nil && c.neg.Has(negKey) {
		return nil, ErrNotFound
	}
	return c.flight.Do(key, func() ([]byte, error) {
		return c.fetchAndCacheBook(key, negKey, translationID, bookCode)
	})
}

func (c *Client) fetchAndCacheBook(key, negKey, translationID, bookCode string) ([]byte, error) {
	if data, ok := c.GetCachedBookUSX(translationID, bookCode); ok {
		return data, nil
	}
	if c.breaker != nil && !c.breaker.Allow() {
		return nil, fmt.Errorf("%w: circuit open for %s", ErrUnavailable, c.ID())
	}
	url := fmt.Sprintf("%s/bibles/%s/usx/%s.usx", c.baseURL, translationID, bookCode)
	data, _, err := doDetachedGET(c.http, bookTimeout, url, "", maxBookBytes)
	if err != nil {
		c.recordBookFetchError(negKey, err)
		return nil, err
	}
	if c.breaker != nil {
		c.breaker.RecordSuccess()
	}
	if !isValidXML(data) {
		return nil, fmt.Errorf("%w: invalid USX XML from %s", ErrMalformedContent, url)
	}
	c.putBookCache(key, data)
	return data, nil
}

func (c *Client) recordBookFetchError(negKey string, err error) {
	if errors.Is(err, ErrNotFound) && c.neg != nil {
		c.neg.Add(negKey)
	}
	if c.breaker != nil {
		c.breaker.RecordError(err)
	}
}

func (c *Client) putBookCache(key string, data []byte) {
	if c.books == nil {
		return
	}
	if putErr := c.books.Put(key, data); putErr != nil {
		log.Printf("cache put failed for %s: %v", key, putErr)
	}
}

func isValidXML(data []byte) bool {
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		_, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return true
		}
		if err != nil {
			return false
		}
	}
}

// EvictBook removes a corrupt cached book entry so the next request re-fetches it.
func (c *Client) EvictBook(translationID, bookCode string) {
	if c.books != nil {
		c.books.Delete("usx:" + translationID + ":" + bookCode)
	}
}
