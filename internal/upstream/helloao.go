package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/LongMorse/LongMorse-Bible/internal/cache"
	"github.com/LongMorse/LongMorse-Bible/internal/usx"
)

const (
	helloAOTimeout      = 30 * time.Second
	helloAOMetaMaxBytes = 8 * 1024 * 1024
	helloAOChapMaxBytes = 4 * 1024 * 1024
)

type helloAOManifest struct {
	Translations []helloAOTranslation `json:"translations"`
}

type helloAOTranslation struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	EnglishName   string          `json:"englishName"`
	ShortName     string          `json:"shortName"`
	Language      string          `json:"language"`
	TextDirection string          `json:"textDirection"`
	LicenseURL    string          `json:"licenseUrl"`
	Website       string          `json:"website"`
	License       json.RawMessage `json:"license"`
}

type helloAOLicense struct {
	PublicDomain  *bool   `json:"publicDomain"`
	Attribution   *string `json:"attribution"`
	CommercialUse *string `json:"commercialUse"`
	Derivatives   *string `json:"derivatives"`
	Copyleft      *bool   `json:"copyleft"`
}

type helloAOBooksResponse struct {
	Books []helloAOBook `json:"books"`
}

type helloAOBook struct {
	ID               string `json:"id"`
	NumberOfChapters int    `json:"numberOfChapters"`
}

// HelloAOClient fetches and caches catalog, books lists, and chapter JSON from bible.helloao.org.
type HelloAOClient struct {
	baseURL string
	http    *http.Client
	content *cache.DiskLRU
	meta    *metaFetcher
	neg     *negativeCache
	breaker *circuitBreaker
	flight  cache.Group
	now     func() time.Time
}

// NewHelloAOClient constructs a HelloAOClient backed by separate content and metadata DiskLRU tiers.
func NewHelloAOClient(baseURL string, contentCache, metaCache *cache.DiskLRU) *HelloAOClient {
	now := time.Now
	hc := &http.Client{Timeout: helloAOTimeout}
	breaker := newCircuitBreaker(now)
	return &HelloAOClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    hc,
		content: contentCache,
		breaker: breaker,
		neg:     newNegativeCache(negativeCacheTTL, negativeCacheMaxEntries, now),
		now:     now,
		meta: &metaFetcher{
			sourceID: "helloao",
			http:     hc,
			meta:     metaCache,
			ttl:      manifestTTL,
			timeout:  manifestTimeout,
			maxBytes: helloAOMetaMaxBytes,
			now:      now,
			breaker:  breaker,
		},
	}
}

// ID returns the source identifier for bible.helloao.org.
func (c *HelloAOClient) ID() string {
	return "helloao"
}

func isAllowedHelloAOLicense(raw json.RawMessage) (allowed bool, isNull bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return false, true
	}
	var lic helloAOLicense
	if err := json.Unmarshal(raw, &lic); err != nil {
		return false, false
	}
	if lic.PublicDomain == nil {
		return false, false
	}
	if *lic.PublicDomain {
		return true, false
	}
	if lic.Attribution == nil || lic.CommercialUse == nil || lic.Derivatives == nil || lic.Copyleft == nil {
		return false, false
	}
	if *lic.Attribution != "required" && *lic.Attribution != "not-required" {
		return false, false
	}
	if *lic.CommercialUse != "allowed" && *lic.CommercialUse != "not-allowed" {
		return false, false
	}
	if *lic.Derivatives != "allowed" && *lic.Derivatives != "not-allowed" {
		return false, false
	}
	return true, false
}

// Manifest implements Source by fetching and license-filtering /api/available_translations.json.
func (c *HelloAOClient) Manifest(_ context.Context) (SourceCatalog, error) {
	raw, err := c.meta.get("meta:helloao:translations", c.baseURL+"/api/available_translations.json")
	if err != nil {
		return SourceCatalog{}, err
	}
	var parsed helloAOManifest
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return SourceCatalog{}, fmt.Errorf("%w: parse helloao available_translations.json: %v", ErrMalformedContent, err)
	}
	translations := make(map[string]CatalogTranslation, len(parsed.Translations))
	nullLicense := make(map[string]CatalogTranslation)
	for _, tr := range parsed.Translations {
		if !TranslationIDRe.MatchString(strings.ToLower(strings.TrimSpace(tr.ID))) {
			continue
		}
		entry := toCatalogTranslation(tr)
		allowed, isNull := isAllowedHelloAOLicense(tr.License)
		if allowed {
			translations[entry.UpstreamID] = entry
		} else if isNull {
			nullLicense[entry.UpstreamID] = entry
		}
	}
	return SourceCatalog{
		SourceID:     c.ID(),
		Translations: translations,
		LicenseNull:  nullLicense,
	}, nil
}

func toCatalogTranslation(tr helloAOTranslation) CatalogTranslation {
	english := strings.TrimSpace(tr.EnglishName)
	local := strings.TrimSpace(tr.Name)
	if english == "" {
		english = local
	}
	if local == "" {
		local = english
	}
	short := strings.TrimSpace(tr.ShortName)
	attr := strings.TrimSpace(tr.Website)
	if attr == "" {
		attr = strings.TrimSpace(tr.LicenseURL)
	}
	return CatalogTranslation{
		UpstreamID: strings.TrimSpace(tr.ID),
		Language:   strings.ToLower(strings.TrimSpace(tr.Language)),
		Direction:  strings.ToLower(strings.TrimSpace(tr.TextDirection)),
		Name: TransName{
			Local:         local,
			LocalAbbrev:   short,
			English:       english,
			EnglishAbbrev: short,
		},
		Copyright: Copyright{
			Attribution:    attr,
			AttributionURL: strings.TrimSpace(tr.LicenseURL),
		},
	}
}

// Books implements Source by lazily fetching /api/{upstreamID}/books.json via the metadata tier.
func (c *HelloAOClient) Books(_ context.Context, upstreamID string) ([]BookInfo, error) {
	path := fmt.Sprintf("/api/%s/books.json", upstreamID)
	cacheKey := "meta:helloao:books:" + upstreamID
	raw, err := c.meta.get(cacheKey, c.baseURL+path)
	if err != nil {
		return nil, err
	}
	var parsed helloAOBooksResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		if c.meta != nil && c.meta.meta != nil {
			c.meta.meta.Delete(cacheKey)
		}
		return nil, fmt.Errorf("%w: parse helloao books.json: %v", ErrMalformedContent, err)
	}
	out := make([]BookInfo, 0, len(parsed.Books))
	for _, b := range parsed.Books {
		code := strings.ToLower(strings.TrimSpace(b.ID))
		if code == "" {
			continue
		}
		out = append(out, BookInfo{Code: code, ChapterCount: b.NumberOfChapters})
	}
	return out, nil
}

// GetChapterJSON fetches and caches one helloao chapter JSON payload in the content DiskLRU tier.
func (c *HelloAOClient) GetChapterJSON(upstreamID, bookCode string, chapter int) ([]byte, error) {
	book := strings.ToUpper(strings.TrimSpace(bookCode))
	key := fmt.Sprintf("helloao:%s:%s:%d", upstreamID, book, chapter)
	if c.content != nil {
		if data, ok := c.content.Get(key); ok {
			return data, nil
		}
	}
	path := fmt.Sprintf("/api/%s/%s/%d.json", upstreamID, book, chapter)
	negKey := c.ID() + ":" + path
	if c.neg != nil && c.neg.Has(negKey) {
		return nil, ErrNotFound
	}
	return c.flight.Do(key, func() ([]byte, error) {
		return c.fetchAndCacheChapter(key, negKey, path)
	})
}

func (c *HelloAOClient) fetchAndCacheChapter(key, negKey, path string) ([]byte, error) {
	if c.content != nil {
		if data, ok := c.content.Get(key); ok {
			return data, nil
		}
	}
	if c.breaker != nil && !c.breaker.Allow() {
		return nil, fmt.Errorf("%w: circuit open for %s", ErrUnavailable, c.ID())
	}
	url := c.baseURL + path
	data, _, err := doDetachedGET(c.http, helloAOTimeout, url, "", helloAOChapMaxBytes)
	if err != nil {
		c.recordChapterError(negKey, err)
		return nil, err
	}
	if c.breaker != nil {
		c.breaker.RecordSuccess()
	}
	if !json.Valid(data) {
		return nil, fmt.Errorf("%w: invalid JSON from %s", ErrMalformedContent, url)
	}
	c.putContentCache(key, data)
	return data, nil
}

func (c *HelloAOClient) recordChapterError(negKey string, err error) {
	if errors.Is(err, ErrNotFound) && c.neg != nil {
		c.neg.Add(negKey)
	}
	if c.breaker != nil {
		c.breaker.RecordError(err)
	}
}

func (c *HelloAOClient) putContentCache(key string, data []byte) {
	if c.content == nil {
		return
	}
	if putErr := c.content.Put(key, data); putErr != nil {
		log.Printf("cache put failed for %s: %v", key, putErr)
	}
}

func (c *HelloAOClient) evictChapter(upstreamID, bookCode string, chapter int) {
	if c.content == nil {
		return
	}
	book := strings.ToUpper(strings.TrimSpace(bookCode))
	c.content.Delete(fmt.Sprintf("helloao:%s:%s:%d", upstreamID, book, chapter))
}

// AssembleChapter implements Source for a single helloao chapter.
func (c *HelloAOClient) AssembleChapter(_ context.Context, req ChapterRequest) (*usx.Document, error) {
	data, err := c.GetChapterJSON(req.UpstreamID, req.Ref.Book, req.Ref.Chapter)
	if err != nil {
		return nil, err
	}
	doc, err := usx.AssembleHelloAOChapter(req.PluginID, req.UnitID, req.Language, req.Title, data, req.Ref, req.Options)
	if errors.Is(err, usx.ErrMalformedJSON) {
		c.evictChapter(req.UpstreamID, req.Ref.Book, req.Ref.Chapter)
		return nil, fmt.Errorf("%w: %v", ErrMalformedContent, err)
	}
	return doc, err
}

// AssemblePassages implements Source for multi-passage assembly from helloao chapter JSON.
// Direct chapter 404 responses map to usx.ErrChapterNotFound for NoticeDocument handling.
func (c *HelloAOClient) AssemblePassages(_ context.Context, req PassagesRequest) (*usx.Document, error) {
	chapters := make(map[usx.HelloAOChapterKey][]byte)
	for _, ref := range req.Refs {
		key := usx.HelloAOChapterKey{Book: strings.ToUpper(ref.Book), Chapter: ref.Chapter}
		if _, ok := chapters[key]; ok {
			continue
		}
		data, err := c.GetChapterJSON(req.UpstreamID, key.Book, key.Chapter)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return nil, usx.ErrChapterNotFound
			}
			return nil, err
		}
		chapters[key] = data
	}
	doc, err := usx.AssembleHelloAOPassages(req.PluginID, req.UnitID, req.Language, req.Title, chapters, req.Refs, req.Options)
	if errors.Is(err, usx.ErrMalformedJSON) {
		for k := range chapters {
			c.evictChapter(req.UpstreamID, k.Book, k.Chapter)
		}
		return nil, fmt.Errorf("%w: %v", ErrMalformedContent, err)
	}
	return doc, err
}
