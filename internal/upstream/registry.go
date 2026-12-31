package upstream

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/LongMorse/LongMorse-Bible/internal/usx"
)

// defaultAliases maps lowercased helloao upstream IDs to canonical fetch.bible lowercase IDs.
// Applied unconditionally so canonical IDs stay stable even when fetch.bible is disabled.
var defaultAliases = map[string]string{
	"bsb":       "eng_bsb",
	"eng_dra":   "eng_drae",
	"eng_cpb":   "eng_kjvp",
	"eng_wbs":   "eng_nwb",
	"eng_rv5":   "eng_rv",
	"eng_oke":   "eng_toe",
	"eng_webpb": "eng_webb",
	"eng_boy":   "eng_bstb",
	"spa_onbv":  "spa_bib",
	"spa_r09":   "spa_rv",
}

// SourceCandidate pairs an upstream Source with the translation ID understood by that source.
type SourceCandidate struct {
	Source     Source
	UpstreamID string
}

// RegistryEntry represents one canonical translation merged across enabled sources.
type RegistryEntry struct {
	CanonicalID string
	Meta        CatalogTranslation
	Candidates  []SourceCandidate
}

// Registry merges catalogs from ordered upstream Sources and coordinates transient fallback.
type Registry struct {
	sources []Source

	mu        sync.RWMutex
	entries   map[string]RegistryEntry
	languages map[string]Language
	lang2to3  map[string]string
}

// NewRegistry constructs a Registry with sources ordered by priority (primary first).
func NewRegistry(sources ...Source) *Registry {
	return &Registry{
		sources:   sources,
		entries:   make(map[string]RegistryEntry),
		languages: make(map[string]Language),
		lang2to3:  make(map[string]string),
	}
}

func canonicalTranslationID(sourceID, upstreamID string) string {
	lower := strings.ToLower(strings.TrimSpace(upstreamID))
	if sourceID == "helloao" {
		if alias, ok := defaultAliases[lower]; ok {
			return alias
		}
	}
	return lower
}

func (r *Registry) loadCatalogs(ctx context.Context) ([]SourceCatalog, error) {
	catalogs := make([]SourceCatalog, 0, len(r.sources))
	var lastErr error
	for _, src := range r.sources {
		cat, err := src.Manifest(ctx)
		if err != nil {
			log.Printf("upstream source %s manifest failed: %v", src.ID(), err)
			lastErr = err
			continue
		}
		catalogs = append(catalogs, cat)
	}
	if len(catalogs) == 0 {
		if lastErr != nil {
			return nil, fmt.Errorf("%w: all upstream sources failed: %v", ErrUnavailable, lastErr)
		}
		return nil, fmt.Errorf("%w: no upstream sources configured", ErrUnavailable)
	}
	return catalogs, nil
}

func (r *Registry) sourceByID(id string) Source {
	for _, s := range r.sources {
		if s.ID() == id {
			return s
		}
	}
	return nil
}

func (r *Registry) buildMerged(ctx context.Context) error {
	catalogs, err := r.loadCatalogs(ctx)
	if err != nil {
		return err
	}
	merged := make(map[string]RegistryEntry)
	languages := make(map[string]Language)
	lang2to3 := make(map[string]string)
	nullPool := make(map[string]SourceCandidate)

	for _, cat := range catalogs {
		src := r.sourceByID(cat.SourceID)
		mergeLanguageMaps(languages, lang2to3, cat)
		recordNullLicenseCandidates(nullPool, src, cat)
		r.mergeSourceTranslations(merged, nullPool, src, cat)
	}

	r.mu.Lock()
	r.entries = merged
	r.languages = languages
	r.lang2to3 = lang2to3
	r.mu.Unlock()
	return nil
}

func mergeLanguageMaps(languages map[string]Language, lang2to3 map[string]string, cat SourceCatalog) {
	for k, v := range cat.Languages {
		if _, exists := languages[k]; !exists {
			languages[k] = v
		}
	}
	for k, v := range cat.Lang2to3 {
		if _, exists := lang2to3[k]; !exists {
			lang2to3[k] = v
		}
	}
}

func recordNullLicenseCandidates(nullPool map[string]SourceCandidate, src Source, cat SourceCatalog) {
	if src == nil {
		return
	}
	for upID, tr := range cat.LicenseNull {
		cid := canonicalTranslationID(cat.SourceID, upID)
		if _, exists := nullPool[cid]; !exists {
			nullPool[cid] = SourceCandidate{Source: src, UpstreamID: tr.UpstreamID}
		}
	}
}

func (r *Registry) mergeSourceTranslations(merged map[string]RegistryEntry, nullPool map[string]SourceCandidate, src Source, cat SourceCatalog) {
	if src == nil {
		return
	}
	for upID, tr := range cat.Translations {
		cid := canonicalTranslationID(cat.SourceID, upID)
		existing, exists := merged[cid]
		if !exists {
			entry := RegistryEntry{
				CanonicalID: cid,
				Meta:        tr,
				Candidates:  []SourceCandidate{{Source: src, UpstreamID: tr.UpstreamID}},
			}
			// Rescue a primary license:null entry when this secondary source supplies an allowed license.
			if primary, ok := nullPool[cid]; ok {
				entry.Candidates = append([]SourceCandidate{primary}, entry.Candidates...)
			}
			merged[cid] = entry
			continue
		}
		// Inherit non-zero Year and Tags from secondary source when primary lacks them.
		if existing.Meta.Year == 0 && tr.Year > 0 {
			existing.Meta.Year = tr.Year
		}
		if len(existing.Meta.Tags) == 0 && len(tr.Tags) > 0 {
			existing.Meta.Tags = tr.Tags
		}
		existing.Candidates = append(existing.Candidates, SourceCandidate{Source: src, UpstreamID: tr.UpstreamID})
		merged[cid] = existing
	}
}

// LookupTranslation returns the merged entry for canonicalID.
func (r *Registry) LookupTranslation(ctx context.Context, canonicalID string) (RegistryEntry, bool, error) {
	if err := r.buildMerged(ctx); err != nil {
		return RegistryEntry{}, false, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.entries[strings.ToLower(strings.TrimSpace(canonicalID))]
	return entry, ok, nil
}

// ListTranslations returns all merged translations across enabled sources.
func (r *Registry) ListTranslations(ctx context.Context) (map[string]RegistryEntry, error) {
	if err := r.buildMerged(ctx); err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]RegistryEntry, len(r.entries))
	for k, v := range r.entries {
		out[k] = v
	}
	return out, nil
}

// Languages returns the merged language metadata and 2-to-3-letter code map.
func (r *Registry) Languages(ctx context.Context) (map[string]Language, map[string]string, error) {
	if err := r.buildMerged(ctx); err != nil {
		return nil, nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.languages, r.lang2to3, nil
}

// Books returns the book list for canonicalID, falling back on transient errors.
func (r *Registry) Books(ctx context.Context, canonicalID string) ([]BookInfo, error) {
	entry, ok, err := r.LookupTranslation(ctx, canonicalID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	var lastErr error
	for i, cand := range entry.Candidates {
		books, err := cand.Source.Books(ctx, cand.UpstreamID)
		if err == nil {
			if i > 0 {
				log.Printf("books fallback served %s from %s (primary failed: %v)", canonicalID, cand.Source.ID(), lastErr)
			}
			return books, nil
		}
		if !IsTransientError(err) {
			return nil, err
		}
		lastErr = err
	}
	return nil, lastErr
}

// AssembleChapter fetches and assembles one chapter with transient-error fallback.
// A fallback 404 after a transient primary error is mapped to ErrUnavailable (HTTP 503).
func (r *Registry) AssembleChapter(ctx context.Context, canonicalID string, req ChapterRequest) (*usx.Document, error) {
	entry, ok, err := r.LookupTranslation(ctx, canonicalID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	return assembleWithFallback(ctx, canonicalID, entry.Candidates, func(c SourceCandidate) (*usx.Document, error) {
		r2 := req
		r2.UpstreamID = c.UpstreamID
		return c.Source.AssembleChapter(ctx, r2)
	})
}

// AssemblePassages fetches and assembles multiple passages with transient-error fallback.
// A fallback 404 / ErrChapterNotFound after a transient primary error is mapped to ErrUnavailable (HTTP 503).
func (r *Registry) AssemblePassages(ctx context.Context, canonicalID string, req PassagesRequest) (*usx.Document, error) {
	entry, ok, err := r.LookupTranslation(ctx, canonicalID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	return assembleWithFallback(ctx, canonicalID, entry.Candidates, func(c SourceCandidate) (*usx.Document, error) {
		r2 := req
		r2.UpstreamID = c.UpstreamID
		return c.Source.AssemblePassages(ctx, r2)
	})
}

func assembleWithFallback(_ context.Context, canonicalID string, candidates []SourceCandidate, fn func(SourceCandidate) (*usx.Document, error)) (*usx.Document, error) {
	var primaryTransientErr error
	for i, cand := range candidates {
		doc, err := fn(cand)
		if err == nil {
			if i > 0 {
				log.Printf("content fallback served %s from %s (primary failed: %v)", canonicalID, cand.Source.ID(), primaryTransientErr)
			}
			return doc, nil
		}
		if i > 0 && (errors.Is(err, ErrNotFound) || errors.Is(err, usx.ErrChapterNotFound)) {
			return nil, fmt.Errorf("%w: fallback source %s missing content after primary failure: %v", ErrUnavailable, cand.Source.ID(), primaryTransientErr)
		}
		if !IsTransientError(err) {
			return nil, err
		}
		primaryTransientErr = err
	}
	return nil, primaryTransientErr
}
