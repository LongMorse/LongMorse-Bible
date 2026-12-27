// Package upstream fetches and caches manifest.json and USX 3.0 book files
// from fetch.bible with ETag revalidation, bounded timeouts, and singleflight.
package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LongMorse/LongMorse-Bible/internal/cache"
	"github.com/LongMorse/LongMorse-Bible/internal/config"
)

const (
	userAgent        = "LongMorse-Bible/0.1 (+https://github.com/LongMorse/LongMorse-Bible)"
	manifestTTL      = 24 * time.Hour
	manifestTimeout  = 10 * time.Second
	bookTimeout      = 30 * time.Second
	maxManifestBytes = 8 * 1024 * 1024
	maxBookBytes     = 16 * 1024 * 1024
)

// ErrNotFound indicates the upstream CDN returned HTTP 404.
var ErrNotFound = errors.New("upstream resource not found")

// ErrUnavailable indicates the upstream CDN returned 429/5xx or network failure.
var ErrUnavailable = errors.New("upstream temporarily unavailable")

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
// or a custom restriction object for non-standard licenses.
type LicenseEntry struct {
	License string `json:"license"`
	URL     string `json:"url"`
}

// UnmarshalJSON parses a LicenseEntry while tolerating custom object `license` values.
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
	flight  cache.Group
	now     func() time.Time

	mu           sync.RWMutex
	manifest     *Manifest
	manifestETag string
	manifestAt   time.Time
}

// NewClient constructs an upstream fetch.bible Client.
func NewClient(baseURL string, bookCache *cache.DiskLRU) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http: &http.Client{
			Timeout: bookTimeout,
		},
		books: bookCache,
		now:   time.Now,
	}
}

// GetManifest returns the cached manifest, refreshing via ETag after manifestTTL.
// On transient upstream errors it falls back to the last-known-good manifest.
func (c *Client) GetManifest(ctx context.Context) (*Manifest, error) {
	c.mu.RLock()
	m, at := c.manifest, c.manifestAt
	c.mu.RUnlock()

	if m != nil && c.now().Sub(at) < manifestTTL {
		return m, nil
	}

	_, err := c.flight.Do("manifest", func() ([]byte, error) {
		return nil, c.refreshManifest()
	})
	_ = ctx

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

func (c *Client) refreshManifest() error {
	c.mu.RLock()
	cur, curETag, curAt := c.manifest, c.manifestETag, c.manifestAt
	c.mu.RUnlock()
	if cur != nil && c.now().Sub(curAt) < manifestTTL {
		return nil
	}
	// Never send If-None-Match when we have no parsed manifest cached in memory.
	if cur == nil {
		curETag = ""
	}
	raw, newETag, err := c.fetchManifestDetached(curETag)
	if err != nil {
		return err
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
		return fmt.Errorf("parse manifest.json: %w", err)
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
		if config.AllLicensesAllowed(tr.LicenseIDs()) {
			allowed[id] = tr
		}
	}
	return &Manifest{
		Translations: allowed,
		Languages:    m.Languages,
		Lang2to3:     m.Lang2to3,
	}
}

func (c *Client) fetchManifestDetached(etag string) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), manifestTimeout)
	defer cancel()
	url := c.baseURL + "/bibles/manifest.json"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // best-effort close
	if resp.StatusCode == http.StatusNotModified {
		return nil, "", nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, "", ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("%w: manifest HTTP %d", ErrUnavailable, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes))
	if err != nil {
		return nil, "", fmt.Errorf("read manifest: %w", err)
	}
	return body, resp.Header.Get("ETag"), nil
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
// using the bounded LRU disk cache and singleflight with detached context.
func (c *Client) GetBookUSX(translationID, bookCode string) ([]byte, error) {
	key := "usx:" + translationID + ":" + bookCode
	if c.books != nil {
		if data, ok := c.books.Get(key); ok {
			return data, nil
		}
	}
	return c.flight.Do(key, func() ([]byte, error) {
		if c.books != nil {
			if data, ok := c.books.Get(key); ok {
				return data, nil
			}
		}
		data, err := c.fetchBookWithRetry(translationID, bookCode)
		if err != nil {
			return nil, err
		}
		if c.books != nil {
			if putErr := c.books.Put(key, data); putErr != nil {
				log.Printf("cache put failed for %s: %v", key, putErr)
			}
		}
		return data, nil
	})
}

// EvictBook removes a corrupt cached book entry so the next request re-fetches it.
func (c *Client) EvictBook(translationID, bookCode string) {
	if c.books != nil {
		c.books.Delete("usx:" + translationID + ":" + bookCode)
	}
}

func (c *Client) fetchBookWithRetry(translationID, bookCode string) ([]byte, error) {
	url := fmt.Sprintf("%s/bibles/%s/usx/%s.usx", c.baseURL, translationID, bookCode)
	for attempt := 0; attempt < 2; attempt++ {
		data, retryWait, err := c.fetchBookOnce(url)
		if err == nil {
			return data, nil
		}
		if !errors.Is(err, ErrUnavailable) || attempt == 1 {
			log.Printf("upstream book fetch failed for %s/%s (attempt %d): %v", translationID, bookCode, attempt+1, err)
			return nil, err
		}
		log.Printf("upstream book fetch transient error for %s/%s (retrying): %v", translationID, bookCode, err)
		if retryWait > 0 && retryWait <= 2*time.Second {
			time.Sleep(retryWait)
		}
	}
	return nil, ErrUnavailable
}

func (c *Client) fetchBookOnce(url string) ([]byte, time.Duration, error) {
	ctx, cancel := context.WithTimeout(context.Background(), bookTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // best-effort close
	if resp.StatusCode == http.StatusNotFound {
		return nil, 0, ErrNotFound
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		var wait time.Duration
		if ra, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After"))); err == nil && ra > 0 {
			wait = time.Duration(ra) * time.Second
		}
		return nil, wait, fmt.Errorf("%w: book HTTP %d", ErrUnavailable, resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, 0, fmt.Errorf("%w: book HTTP %d", ErrUnavailable, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBookBytes))
	if err != nil {
		return nil, 0, fmt.Errorf("read book USX: %w", err)
	}
	return data, 0, nil
}
