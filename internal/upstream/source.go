package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LongMorse/LongMorse-Bible/internal/cache"
	"github.com/LongMorse/LongMorse-Bible/internal/usx"
)

const (
	negativeCacheTTL        = 5 * time.Minute
	negativeCacheMaxEntries = 2048
	breakerTransientLimit   = 3
	breakerRateLimitLimit   = 2
	breakerDefaultCooldown  = 30 * time.Second
	breakerMaxCooldown      = 5 * time.Minute
)

// TranslationIDRe validates canonical and upstream translation IDs.
var TranslationIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// ErrNotFound indicates the upstream CDN returned HTTP 404.
var ErrNotFound = errors.New("upstream resource not found")

// ErrUnavailable indicates a transient upstream failure (429/5xx/timeout/network or open breaker).
var ErrUnavailable = errors.New("upstream temporarily unavailable")

// ErrMalformedContent indicates an upstream payload could not be parsed as valid XML or JSON.
var ErrMalformedContent = errors.New("upstream content could not be parsed")

// HTTPError carries an upstream HTTP status code and optional Retry-After wait duration.
type HTTPError struct {
	StatusCode int
	RetryAfter time.Duration
	URL        string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("upstream HTTP %d", e.StatusCode)
}

// Unwrap maps 404 to ErrNotFound and 429/5xx to ErrUnavailable.
// Non-429 4xx statuses do not unwrap to ErrUnavailable so callers do not retry or fall back.
func (e *HTTPError) Unwrap() error {
	if e.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if e.StatusCode == http.StatusTooManyRequests || e.StatusCode >= 500 {
		return ErrUnavailable
	}
	return nil
}

// IsTransientError reports whether err represents a transient failure eligible for fallback and breaker tracking.
func IsTransientError(err error) bool {
	return errors.Is(err, ErrUnavailable)
}

// Source defines the contract implemented by each upstream Bible provider.
type Source interface {
	ID() string
	Manifest(ctx context.Context) (SourceCatalog, error)
	Books(ctx context.Context, upstreamID string) ([]BookInfo, error)
	AssembleChapter(ctx context.Context, req ChapterRequest) (*usx.Document, error)
	AssemblePassages(ctx context.Context, req PassagesRequest) (*usx.Document, error)
}

// SourceCatalog holds one source's license-filtered catalog manifest.
type SourceCatalog struct {
	SourceID     string
	Translations map[string]CatalogTranslation
	// LicenseNull holds entries whose upstream license was null/missing so Registry
	// can keep them when another source supplies an allowed license for the same ID.
	LicenseNull map[string]CatalogTranslation
	Languages   map[string]Language
	Lang2to3    map[string]string
}

// CatalogTranslation is the source-agnostic metadata for one translation.
type CatalogTranslation struct {
	UpstreamID string
	Language   string
	Name       TransName
	Year       int
	Direction  string
	Copyright  Copyright
	Tags       []string
	// Books is populated when the manifest itself carries the full book list (e.g., fetch.bible).
	Books []string
}

// DisplayName returns the preferred display name for uiLang.
func (t CatalogTranslation) DisplayName(uiLang string) string {
	if uiLang != "en" && strings.TrimSpace(t.Name.Local) != "" {
		return strings.TrimSpace(t.Name.Local)
	}
	if strings.TrimSpace(t.Name.English) != "" {
		return strings.TrimSpace(t.Name.English)
	}
	return strings.TrimSpace(t.Name.Local)
}

// Abbrev returns the preferred abbreviation for uiLang.
func (t CatalogTranslation) Abbrev(uiLang string) string {
	if uiLang != "en" && strings.TrimSpace(t.Name.LocalAbbrev) != "" {
		return strings.TrimSpace(t.Name.LocalAbbrev)
	}
	if strings.TrimSpace(t.Name.EnglishAbbrev) != "" {
		return strings.TrimSpace(t.Name.EnglishAbbrev)
	}
	return strings.TrimSpace(t.Name.LocalAbbrev)
}

// LicenseIDs returns non-empty license ID strings declared for this translation.
func (t CatalogTranslation) LicenseIDs() []string {
	out := make([]string, 0, len(t.Copyright.Licenses))
	for _, l := range t.Copyright.Licenses {
		if l.License != "" {
			out = append(out, l.License)
		}
	}
	return out
}

// BookInfo describes one book available in a translation.
// ChapterCount is 0 when the source manifest does not include chapter counts.
type BookInfo struct {
	Code         string
	ChapterCount int
}

// ChapterRequest specifies a single chapter assembly request for a Source.
type ChapterRequest struct {
	UpstreamID string
	PluginID   string
	UnitID     string
	Language   string
	Title      string
	Ref        usx.PassageRef
	Options    usx.AssembleOptions
}

// PassagesRequest specifies a multi-passage assembly request for a Source.
type PassagesRequest struct {
	UpstreamID string
	PluginID   string
	UnitID     string
	Language   string
	Title      string
	Refs       []usx.PassageRef
	Options    usx.AssembleOptions
}

type metaEnvelope struct {
	ETag      string          `json:"etag,omitempty"`
	FetchedAt time.Time       `json:"fetchedAt"`
	Body      json.RawMessage `json:"body"`
}

func parseRetryAfter(header string) time.Duration {
	if ra, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && ra > 0 {
		return time.Duration(ra) * time.Second
	}
	return 0
}

func doDetachedGET(client *http.Client, timeout time.Duration, url, etag string, maxBytes int64) (body []byte, newETag string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // best-effort close
	if resp.StatusCode == http.StatusNotModified {
		return nil, "", nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", &HTTPError{
			StatusCode: resp.StatusCode,
			RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After")),
			URL:        url,
		}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return nil, "", fmt.Errorf("%w: read %s: %v", ErrUnavailable, url, err)
	}
	return data, resp.Header.Get("ETag"), nil
}

// negativeCache is a bounded in-memory TTL cache for HTTP 404 responses.
type negativeCache struct {
	mu      sync.Mutex
	entries map[string]time.Time
	ttl     time.Duration
	max     int
	now     func() time.Time
}

func newNegativeCache(ttl time.Duration, maxEntries int, now func() time.Time) *negativeCache {
	if now == nil {
		now = time.Now
	}
	return &negativeCache{
		entries: make(map[string]time.Time),
		ttl:     ttl,
		max:     maxEntries,
		now:     now,
	}
}

func (n *negativeCache) Has(key string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	exp, ok := n.entries[key]
	if !ok {
		return false
	}
	if !n.now().Before(exp) {
		delete(n.entries, key)
		return false
	}
	return true
}

func (n *negativeCache) Add(key string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	now := n.now()
	for k, exp := range n.entries {
		if !now.Before(exp) {
			delete(n.entries, k)
		}
	}
	if len(n.entries) >= n.max {
		n.evictOldest()
	}
	n.entries[key] = now.Add(n.ttl)
}

func (n *negativeCache) evictOldest() {
	var oldestKey string
	var oldestExp time.Time
	first := true
	for k, exp := range n.entries {
		if first || exp.Before(oldestExp) {
			oldestKey = k
			oldestExp = exp
			first = false
		}
	}
	if !first {
		delete(n.entries, oldestKey)
	}
}

// circuitBreaker tracks transient errors for one upstream source.
// State transitions: closed -> open -> half-open -> closed (or open on probe failure).
type circuitBreaker struct {
	mu         sync.Mutex
	state      string // "closed", "open", "half-open"
	failures   int
	rateLimits int
	openUntil  time.Time
	now        func() time.Time
}

func newCircuitBreaker(now func() time.Time) *circuitBreaker {
	if now == nil {
		now = time.Now
	}
	return &circuitBreaker{
		state: "closed",
		now:   now,
	}
}

// Allow reports whether a request may proceed to the upstream source.
func (cb *circuitBreaker) Allow() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	switch cb.state {
	case "closed":
		return true
	case "open":
		if !cb.now().Before(cb.openUntil) {
			cb.state = "half-open"
			return true
		}
		return false
	default: // "half-open": only 1 probe allowed at a time
		return false
	}
}

// RecordSuccess closes the breaker and resets failure counters.
func (cb *circuitBreaker) RecordSuccess() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.state = "closed"
	cb.failures = 0
	cb.rateLimits = 0
	cb.openUntil = time.Time{}
}

// RecordError updates breaker state for err. Non-transient errors are ignored.
func (cb *circuitBreaker) RecordError(err error) {
	if !IsTransientError(err) {
		return
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()
	var httpErr *HTTPError
	is429 := errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusTooManyRequests
	var retryAfter time.Duration
	if httpErr != nil {
		retryAfter = httpErr.RetryAfter
	}
	if cb.state == "half-open" {
		cb.trip(retryAfter)
		return
	}
	cb.failures++
	if is429 {
		cb.rateLimits++
	} else {
		cb.rateLimits = 0
	}
	if cb.failures >= breakerTransientLimit || cb.rateLimits >= breakerRateLimitLimit {
		cb.trip(retryAfter)
	}
}

func (cb *circuitBreaker) trip(retryAfter time.Duration) {
	cooldown := breakerDefaultCooldown
	if retryAfter > 0 {
		cooldown = retryAfter
	}
	if cooldown > breakerMaxCooldown {
		cooldown = breakerMaxCooldown
	}
	cb.state = "open"
	cb.openUntil = cb.now().Add(cooldown)
	cb.failures = 0
	cb.rateLimits = 0
}

// metaFetcher persists metadata JSON responses in a DiskLRU envelope with TTL, ETag, and stale-on-error fallback.
type metaFetcher struct {
	sourceID string
	http     *http.Client
	meta     *cache.DiskLRU
	flight   cache.Group
	ttl      time.Duration
	timeout  time.Duration
	maxBytes int64
	now      func() time.Time
	breaker  *circuitBreaker
}

func (m *metaFetcher) get(cacheKey, url string) ([]byte, error) {
	if env, ok := m.readEnvelope(cacheKey); ok && m.now().Sub(env.FetchedAt) < m.ttl {
		return env.Body, nil
	}
	return m.flight.Do(cacheKey, func() ([]byte, error) {
		return m.refresh(cacheKey, url)
	})
}

func (m *metaFetcher) refresh(cacheKey, url string) ([]byte, error) {
	cur, hasCur := m.readEnvelope(cacheKey)
	if hasCur && m.now().Sub(cur.FetchedAt) < m.ttl {
		return cur.Body, nil
	}
	if m.breaker != nil && !m.breaker.Allow() {
		return m.staleOrErr(cur, hasCur, fmt.Errorf("%w: circuit open for %s", ErrUnavailable, m.sourceID))
	}
	etag := ""
	if hasCur {
		etag = cur.ETag
	}
	body, newETag, err := doDetachedGET(m.http, m.timeout, url, etag, m.maxBytes)
	if err != nil {
		if m.breaker != nil {
			m.breaker.RecordError(err)
		}
		if hasCur {
			log.Printf("upstream metadata refresh failed for %s (serving stale cache): %v", cacheKey, err)
		}
		return m.staleOrErr(cur, hasCur, err)
	}
	if m.breaker != nil {
		m.breaker.RecordSuccess()
	}
	return m.storeOrRevalidate(cacheKey, url, cur, hasCur, body, newETag)
}

func (m *metaFetcher) staleOrErr(cur metaEnvelope, hasCur bool, err error) ([]byte, error) {
	if hasCur {
		return cur.Body, nil
	}
	return nil, err
}

func (m *metaFetcher) storeOrRevalidate(cacheKey, url string, cur metaEnvelope, hasCur bool, body []byte, newETag string) ([]byte, error) {
	if body == nil {
		if !hasCur {
			return nil, fmt.Errorf("%w: unexpected 304 without cached %s", ErrUnavailable, cacheKey)
		}
		cur.FetchedAt = m.now()
		m.writeEnvelope(cacheKey, cur)
		return cur.Body, nil
	}
	if !json.Valid(body) {
		return nil, fmt.Errorf("%w: invalid JSON from %s", ErrMalformedContent, url)
	}
	m.writeEnvelope(cacheKey, metaEnvelope{ETag: newETag, FetchedAt: m.now(), Body: body})
	return body, nil
}

func (m *metaFetcher) readEnvelope(key string) (metaEnvelope, bool) {
	if m.meta == nil {
		return metaEnvelope{}, false
	}
	raw, ok := m.meta.Get(key)
	if !ok {
		return metaEnvelope{}, false
	}
	var env metaEnvelope
	if err := json.Unmarshal(raw, &env); err != nil || len(env.Body) == 0 {
		m.meta.Delete(key)
		return metaEnvelope{}, false
	}
	return env, true
}

func (m *metaFetcher) writeEnvelope(key string, env metaEnvelope) {
	if m.meta == nil {
		return
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return
	}
	if err := m.meta.Put(key, raw); err != nil {
		log.Printf("metadata cache put failed for %s: %v", key, err)
	}
}
