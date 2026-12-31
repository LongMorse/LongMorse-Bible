# Plan: Add `bible.helloao.org` as Primary Source (Issue #1)

## Status

Planned.

## Context & Goal

`fetch.bible` serves only the 66-book Protestant canon, omitting deuterocanonical/apocryphal books needed for Catholic/Orthodox canons and all 20 deuterocanonical readings in the Revised Common Lectionary (RCL). As of 2026-12-31, `bible.helloao.org` (`helloao`) serves a larger catalog (`1,541` translations vs. `1,464`, `1,178` ISO 639-3 languages vs. `1,150`) and includes full deuterocanonical/apocryphal books (e.g., `eng_kja`: 80 books, `eng_weu`: 81 books, `eng_dra`: 73 books, `eng_webc`: 73 books). `fetch.bible` retains 5 ISO 639-3 languages (`kne`, `nhr`, `rai`, `tcz`, `zsm`) and a small set of English editions (e.g., `eng_oeb`, `eng_oebc`, `eng_pev`, `eng_ett`, `eng_bstj`, `eng_bstjb`) not present in `helloao`.

This plan adds `helloao` as the **primary** source and keeps `fetch.bible` as the **secondary** source behind a shared source interface so additional sources can be added without changing server handlers or reading-plan logic.

## Agreed Design Decisions

1. **Canonical translation IDs (backward compatibility):**
   * Keep `fetch.bible`-style lowercase IDs where a translation exists in both sources (e.g., `eng_bsb`, `eng_webu`, `eng_drae`, `spa_rv`) so existing `LongMorse` listening threads, bookmarks, and reading-plan refs remain valid.
   * Use lowercased `helloao` IDs for `helloao`-only translations.
   * Apply the alias table unconditionally so canonical IDs stay stable even when `fetch.bible` is disabled.

2. **Deduplication & priority:**
   * Match translations across sources by case-insensitive ID plus an explicit alias table (`helloao` lowercase ID → canonical `fetch.bible` lowercase ID) for known differences — complete initial table: `eng_dra` → `eng_drae`, `eng_cpb` → `eng_kjvp`, `eng_wbs` → `eng_nwb`, `eng_rv5` → `eng_rv`, `eng_oke` → `eng_toe`, `eng_webpb` → `eng_webb`, `eng_boy` → `eng_bstb`, `spa_onbv` → `spa_bib`, `spa_r09` → `spa_rv` (extensible if more pairs are discovered).
   * Always prefer `helloao` when a translation is available in both sources.
   * **Partial-outage catalog merge:** return the merged catalog from whichever enabled source(s) succeed (logging the failure); return HTTP `503` only when all enabled sources fail with no stale cache.

3. **License filtering (`helloao` & `fetch.bible`):**
   * Policy rationale: `LongMorse` provides attribution, is non-commercial, and creates no derivatives, so licenses restricting commercial use, derivatives, or requiring attribution/share-alike are allowed.
   * Allow open/freely-usable licenses on `fetch.bible`'s allowlist (`public`, `cc-by`, `cc-by-sa`, `cc-by-nc`, `cc-by-nc-sa`, `cc-by-nd`, `cc-by-nc-nd`).
   * Also allow `fetch.bible` structured license objects with `forbid_limitless == false && forbid_other == false` (where `forbid_limitless` forbids unrestricted redistribution/printing beyond standard attribution/NC/ND/SA terms and `forbid_other` indicates custom/non-standard restrictions). As of 2026-12-31, this allows `cop_shc`, `eng_net`, `nld_nbg`, `spa_rvg`, and `swe_fol`.
   * Map `helloao`'s structured license object to the same policy (schema and fail-closed pointer parsing specified in Architecture below).
   * For `helloao` entries with `license: null` (`17` entries as of 2026-12-31), **exclude** them when no allowed license is known. Where a matching `fetch.bible` entry carries an allowed license (`dan_det`, `ron_btf`, plus the 5 structured-license IDs above), keep the translation using `fetch.bible`'s license metadata, leaving `10` entries excluded.

4. **Canon & deuterocanonical book discovery:**
   * Reuse the existing top-level `bible.canon` thread setting in `LongMorse-Bible`'s `settingsSchema` (`protestant`, `catholic`, `orthodox-eastern`, etc.).
   * **Important API quirk:** `helloao`'s `/api/available_translations.json` caps `numberOfBooks` at `66`. Do **not** trust `numberOfBooks` for canon filtering or book presence; fetch `/api/{id}/books.json` lazily for outlines, translation book-list browse, and reading-plan content.
   * Regular single-chapter content requests fetch chapter JSON directly without blocking on `books.json`.
   * Root/language browse and search make zero book/chapter fetches.

5. **Fetch & cache granularity (two disk tiers + negative cache):**
   * **Metadata tier:** Persist `fetch.bible`'s `manifest.json`, `helloao`'s `/api/available_translations.json`, and `/api/{id}/books.json` with a `24h` positive TTL, ETag revalidation, and stale-on-error fallback, isolated from chapter-tier eviction across restarts.
   * **Content tier:** Persist raw bytes for `fetch.bible` per-book USX 3.0 XML and `helloao` per-chapter JSON (`/api/{id}/{book}/{chapter}.json`). Do **not** download `complete.json` (full-Bible JSON per translation).
   * **Payload validation:** Validate freshly fetched JSON/XML before writing to disk cache so corrupt upstream responses do not pollute either tier, while still evicting pre-existing corrupt cache entries on read failure.
   * **Bounded in-memory negative cache (`5m` TTL, HTTP `404` only):** Shared across both sources; prunes expired entries on insert and evicts the oldest timestamp if still over cap. Never caches `5xx`, `429`, timeout, or network errors.

6. **Cross-source runtime fallback:**
   * Always serve from disk cache when warm.
   * On cache miss for a translation present in both sources, if `helloao` returns `5xx`, `429`, timeout, or network error, fall back to `fetch.bible` and log the source served.
   * Do **not** fall back on `404`, non-`429` `4xx`, or malformed content.
   * When falling back from a transient `helloao` error to `fetch.bible`, do **not** surface a `fetch.bible` `404` (e.g., for a deuterocanonical book) as a permanent `404` or negative-cache it — return HTTP `503`.
   * **Accepted tradeoff:** transparent fallback may exhibit minor versification or structural differences across editions (e.g., Psalms numbering or headings).
   * **Metadata (`books.json`) precedence:** (1) fresh metadata cache, (2) live fetch, (3) stale `helloao` `books.json` from metadata cache, (4) `fetch.bible` manifest book list only when no cached `helloao` `books.json` exists.

7. **Circuit breaker & malformed-content errors:**
   * Maintain a source-scoped circuit breaker / cooldown window (shared across both sources) so outages or rate limits short-circuit cache misses directly to the fallback source instead of paying per-request failure latency. Defaults: open after `3` consecutive transient failures or `2` consecutive `429`s (`429` increments both counters; `1` logical attempt = `1` breaker event, with no internal retry before recording a failure), `30s` default cooldown (or `Retry-After` clamped to `5m` max), `1` half-open probe request at a time, close on success / re-open on failure.
   * Keep upstream fetches on detached contexts so client disconnects never trip the circuit breaker.
   * Treat malformed USX XML and malformed `helloao` JSON uniformly: evict the bad cache entry inside the source/cache layer and return HTTP `502`.

8. **Parser parity bar:**
   * Build a `helloao` JSON parser with **structural parity** to the USX 3.0 XML parser: prose, poetry/line breaks, section headings (`visual-only` vs. `keyed` per `keySectionHeadings`), psalm superscriptions (`d` / visual-only), verse annotations/numbers, footnotes stripped, and verse-range slicing.
   * Verify parity using differential tests on overlapping chapters plus at least one static deuterocanonical `helloao` chapter fixture.

9. **Source configuration & extensibility:**
   * Remove `LONGMORSE_BIBLE_UPSTREAM_URL` and the `-upstream` CLI flag with no compatibility alias.
   * Configure sources via environment variables (unset uses the default; explicit empty string `""` disables that source; startup returns an error if all sources are disabled):
     * `LONGMORSE_BIBLE_HELLOAO_URL` (default `https://bible.helloao.org`)
     * `LONGMORSE_BIBLE_FETCHBIBLE_URL` (default `https://v1.fetch.bible`)
   * Define a shared source interface so adding future sources requires no changes to server handlers or reading-plan logic.

## Architecture & Concrete Scope

### 1. Shared `Source` interface & catalog merger (`internal/upstream/`)

* **`source.go` (new):** Define `Source` interface and core types so `server` stays source-agnostic:
  * `Source`: `ID() string`, `Manifest(ctx) (SourceCatalog, error)`, `Books(ctx, upstreamID) ([]BookInfo, error)`, `AssembleChapter(ctx, req ChapterRequest) (*usx.Document, error)`, `AssemblePassages(ctx, req PassagesRequest) (*usx.Document, error)`.
  * `SourceCatalog` (per-source manifest) and `CatalogTranslation` (preserving existing fields: `DisplayName`, `Abbrev`, `LicenseIDs`, `Year`, `Tags`, plus `Language`, `Direction`, `Copyright.Attribution`).
  * `BookInfo`: `{ Code string, ChapterCount int }` (`ChapterCount == 0` when omitted, e.g., `fetch.bible`).
  * `ChapterRequest` / `PassagesRequest`: carry upstream ID, book/chapter or passage ranges, and `usx.AssembleOptions`.
  * In `AssemblePassages`, a direct chapter `404` maps to `usx.ErrChapterNotFound` (for `NoticeDocument` handling in `plans.go:345-348`), while a fallback `fetch.bible` `404` after a transient `helloao` failure maps to `ErrUnavailable` (HTTP `503`).
  * Error types: new sentinel `ErrMalformedContent` generalizing `usx.ErrMalformedXML` (distinct from `ErrUnavailable`), plus typed `HTTPError{StatusCode int, RetryAfter time.Duration}` so `404`, `429`, `5xx`, and non-`429` `4xx` are distinguishable.
  * Export `TranslationIDRe` (`^[a-z0-9][a-z0-9_-]{0,63}$`, moved from `internal/server/server.go:32` to avoid an `internal/server` ↔ `internal/upstream` import cycle); reference it from `server.go:383,573` and `plans.go:136,288`.
  * Shared helpers used by both `fetchbible.go` and `helloao.go`:
    * **Metadata-envelope helper:** `{ etag, fetchedAt, body }` disk envelope, `24h` positive TTL, `singleflight`, stale-on-error fallback, detached-context GET with `userAgent` + `io.LimitReader`, and `Retry-After` parsing.
    * **Negative cache helper:** bounded in-memory `map[string]time.Time`, `5m` TTL, prune expired on insert, evict oldest timestamp if over `2048` distinct `<sourceID>:<canonicalRequestPath>` keys, injectable clock.
    * **Circuit breaker helper:** `closed` / `open` / `half-open`, injectable clock, `429` increments both consecutive-`429` (`2`) and general transient (`3`) counters, `1` logical attempt = `1` breaker event.
* **`registry.go` (new):** Merged `Registry` ordered by source priority (`helloao` primary, `fetch.bible` secondary):
  * Builds canonical ID ↔ per-source `upstreamID` mapping using case-insensitive ID matching plus the explicit alias table (`helloao` lowercase ID → canonical `fetch.bible` lowercase ID, applied unconditionally even when `fetch.bible` is disabled).
  * Tracks ordered candidate sources per canonical translation ID for cache-miss fallback on transient errors.
  * Carries structured metadata (`Language`, `Year`, `Direction`, `Copyright.Attribution`, `Tags`) on each entry so callers never infer language from `langPrefix(id)` (which splits on `_`, failing for raw `helloao` IDs without `_` such as `BSB` — aliased to `eng_bsb` — and `ENGWEBP` — canonical `engwebp`). Validate lowercased `helloao` IDs against `TranslationIDRe`.
  * Exposes `LookupTranslation(canonicalID)`, `Languages()`, `ListTranslations()`, `Books(ctx, canonicalID)` (owning `books.json` → stale → `fetch.bible` fallback), `AssembleChapter(ctx, canonicalID, req)`, and `AssemblePassages(ctx, canonicalID, req)` (owning transient-error fallback and fallback-`404` → `503`).
  * Implements partial-outage degraded-mode catalog merge per Decision 2.
* **`fetchbible.go` (existing):** Adapt existing `fetch.bible` client to implement `Source` (preserving ETag revalidation, `singleflight`, detached upstream contexts, and existing tests).
  * Reuse the shared metadata-envelope helper for `manifest.json`, the shared negative cache, and the shared circuit breaker (removing internal retry in `fetchBookWithRetry` before recording breaker events).
  * Return `ChapterCount: 0` in `BookInfo`.
  * Parse structured license objects using `*bool` pointer fields for `forbid_limitless` and `forbid_other` so missing keys fail closed.
  * Return typed `HTTPError` so `404`, `429`, `5xx`, and other `4xx` are distinguishable.
* **`helloao.go` (new):** Implement `Source` for `helloao`:
  * Expected JSON schemas:
    * `/api/available_translations.json`: `{ "translations": [ { "id", "name", "englishName", "shortName", "language", "textDirection", "numberOfBooks", "licenseUrl", "website", "license": { "publicDomain": bool, "attribution": string, "commercialUse": string, "derivatives": string, "copyleft": bool } | null } ] }`.
    * `/api/{id}/books.json`: `{ "translation": { ... }, "books": [ { "id", "name", "commonName", "shortName", "title", "order", "firstChapterNumber", "lastChapterNumber", "numberOfChapters", "totalNumberOfVerses", ... } ] }` (verified against live `/api/BSB/books.json` on 2026-12-31).
    * `/api/{id}/{book}/{chapter}.json`: `{ "chapter": { "number": int, "content": [ ... ], "footnotes": [ { "noteId", "caller", "text", "reference": { "chapter", "verse" } } ] } }`. Top-level content items are discriminated by `"type"` (`"heading"`, `"line_break"`, `"verse"`, `"hebrew_subtitle"`). Inline arrays contain strings, formatted-text objects (`text`, `poem`, `wordsOfJesus`, `descriptive`, `lineBreak`, `paragraph`), or note objects identified by a `"noteId"` field. See **Reference & Verified API Samples** below.
  * Reuse the shared metadata-envelope helper for `/api/available_translations.json` and `/api/{id}/books.json` in the **metadata `cache.DiskLRU` tier** (following the `books.json` precedence in Decision 6).
  * Map `helloao`'s structured `license` object using pointer fields (`publicDomain *bool`, `attribution *string`, `commercialUse *string`, `derivatives *string`, `copyleft *bool`): allow when `publicDomain != nil && *publicDomain`, or when `publicDomain != nil && !*publicDomain` and all other four pointer fields are non-nil (any non-nil `copyleft` bool is allowed) with `attribution ∈ {"required", "not-required"}`, `commercialUse ∈ {"allowed", "not-allowed"}`, `derivatives ∈ {"allowed", "not-allowed"}`. Fail closed on `null`, missing fields, or unrecognized enum strings.
  * Map `helloao` metadata (`Language`, `Direction`, `DisplayName`, `Abbrev`, `Copyright.Attribution`). During catalog merge, inherit non-zero `Year` and `Tags` from `fetch.bible` when `helloao` lacks them.
  * Lazily fetch & cache `/api/{id}/{book}/{chapter}.json` in the **content `cache.DiskLRU` tier** (uppercase USX book code as required by `helloao`), validating JSON with `json.Valid` (and USX via XML tokenization/existing parse check in `fetchbible.go`) before calling `DiskLRU.Put`.
  * For multi-chapter `AssemblePassages`, deduplicate distinct `(book, chapter)` fetches across requested passage ranges; map a direct chapter `404` to `usx.ErrChapterNotFound` and propagate/fall back on transient errors (`5xx`, `429`, timeout, network).
  * Evict malformed cached payloads inside `helloao.go` / shared helper when reading and parsing a cached entry; return typed errors distinguishing `404`, `ErrMalformedContent`, non-`429` `4xx`, and transient `5xx`/`429`/network/timeout errors.
  * Reuse the shared negative cache and shared circuit breaker (no internal retry before recording breaker failures).

### 2. `helloao` JSON parser (`internal/usx/`)

* **`helloao.go` (new):** Place the `helloao` parser in `internal/usx/helloao.go` to reuse unexported helpers in existing `parser.go` (`parseVerseNumber`, `verseOverlaps`, `wrapHeadingRuns`, `wrapAnnotationRuns`, `compactRuns`).
* Parse `helloao`'s chapter JSON (`chapter.content` array containing `heading`, `line_break` [with optional `"paragraph"`], `verse`, and `hebrew_subtitle` items, plus inline string / `noteId` / formatted-text objects with `text`, `poem`, `wordsOfJesus`, `descriptive`, `lineBreak`, `paragraph`).
* Handle psalm superscriptions in **both** representations seen in `helloao`: top-level `type: "hebrew_subtitle"` items and inline `{ "text": "...", "descriptive": true }` objects inside verse 1 (e.g., `BSB/PSA/3`).
* Produce `usx.Document` using the **same** block/run model, `BlockIDPrefix` + `RangeIndices` stability, `KeySectionHeadings` (`visual-only` vs. `keyed`), psalm superscription (`annotationType: "superscription"`, `playability: "visual-only"`), and verse-range slicing rules (including sub-verse/combined-verse warnings) as `internal/usx/parser.go`.
* Strip inline footnote/cross-reference note objects (identified by a `noteId` field) from playable text, matching USX parser behavior.
* Keep `gocognit <= 15` and `nestif` compliant across both production and test files (per `.golangci.yml`).

### 3. Configuration, CLI & docs (`internal/config/`, `cmd/longmorse-bible/`, docs)

* **`config.go` (existing) & `main.go` (existing):**
  * Remove `LONGMORSE_BIBLE_UPSTREAM_URL` and the `-upstream` CLI flag.
  * Add `HelloAOBaseURL` (`LONGMORSE_BIBLE_HELLOAO_URL`, default `https://bible.helloao.org`) and `FetchBibleBaseURL` (`LONGMORSE_BIBLE_FETCHBIBLE_URL`, default `https://v1.fetch.bible`). Unset uses the default; explicit empty string disables that source.
  * Raise content tier `DefaultCacheMaxEntries` from `500` to `10000` (keeping `DefaultCacheMaxMB = 256`) and add metadata tier constants (`DefaultMetadataCacheMaxEntries = 2000`, `DefaultMetadataCacheMaxMB = 32`). Instantiate two `cache.NewDiskLRU` caches in `content/` and `metadata/` subdirectories under `*cacheDir` with no changes to `internal/cache/cache.go` (`evictLocked()` is an O(N) map scan over up to `10000` content / `2000` metadata entries). No new env var for entry counts.
  * Validate URLs (`http`/`https` scheme + non-empty host) and return an error at startup if both sources are disabled.
  * Update `IsObsolete` to remove `if year == 0 { return true }` while keeping the `"niche"` / `"archaic"` tag check when `year == 0`.
  * Construct enabled sources in priority order (`helloao`, then `fetch.bible`).
* **`deploy/podman-compose.yml` (existing) & `docs/self-hosting/README.md` (existing):** Replace references to the removed `LONGMORSE_BIBLE_UPSTREAM_URL` env var and `-upstream` flag, and update the hardcoded `500`-entry cache cap in `docs/self-hosting/README.md:44,50` to `10000` (noting the `2000`-entry metadata tier).

### 4. Server integration (`internal/server/`)

* **`server.go` (existing) & `plans.go` (existing):**
  * Update `server.New` / `server.NewWithPlans` and handler fields to use `*upstream.Registry` instead of `*upstream.Client`.
  * Use the catalog entry's structured `Language` field rather than `langPrefix(id)` when grouping and filtering translations in `/v1/browse` and `/v1/search`, and replace `iso3To2(langPrefix(...))` calls in `/v1/outline` and `/v1/content` (`server.go:428,601`, `plans.go:175,256`).
  * On `/v1/browse?node=<trID>` (book list / chapter drill-down) and `/v1/outline/{workRef}` (regular Bible works and reading plans):
    * Fetch book lists lazily via `registry.Books(ctx, canonicalID)`, applying `bible.canon` for regular works.
    * Update `buildBookOutlineNode` to use `BookInfo.ChapterCount` when `> 0`, otherwise falling back to `GetCachedBookUSX` (for `fetch.bible` when cached) and then `canon.ChapterCount`.
    * Mark missing books in reading plans `(unavailable)` using the real book list from `/api/{id}/books.json` (fixing RCL's 20 deuterocanonical readings).
  * On `/v1/content/...`:
    * Regular chapter requests fetch chapter JSON directly without blocking on `books.json`.
    * Replace `translationHasBook(tr, book)` in `handlePlanContent` with the translation's lazy `Books()` list so deuterocanonical RCL readings are served instead of returning `"Book <CODE> is not available"` notices.
    * Serve from the primary source; on transient error (`5xx`, `429`, timeout, network), fall back to secondary source if present in the merged `Registry` and log the source served. Map fallback `fetch.bible` `404` to HTTP `503`.
    * Generalize `writeUpstreamErr` / content handlers:
      * `ErrMalformedContent` → HTTP `502`, JSON code `"upstream_invalid_content"`, message `"upstream content could not be parsed"` (cache eviction itself happens inside the source/cache layer).
      * Non-`429` `4xx` upstream errors (other than `404`) → HTTP `502`, JSON code `"upstream_error"` (no retry, no fallback, does not trip breaker).
  * Update `/v1/help` copyright/attribution copy in both `"en"` and `"es"` entries of `uiMessages` (`server.go:454-489`) to credit `bible.helloao.org` alongside `fetch.bible` and reading-plan sources.

## Testing & Verification Plan

* **Unit tests — `internal/upstream`:**
  * Merged catalog priority, case-insensitive ID + unconditional alias table deduplication, canonical ID preservation (`eng_bsb`, `eng_drae`, `spa_rv`, etc.) even when `fetch.bible` is disabled.
  * Partial-outage catalog merge (one source down returns the other; both down with no stale cache returns `503`).
  * `helloao` and `fetch.bible` structured license parsing with pointer fields (including failing closed on `null`, missing keys, and unknown enum strings).
  * Transient error fallback (`5xx`/`429`/timeout/network → secondary source), mapping fallback `fetch.bible` `404` to `503`, and no fallback on `404`, non-`429` `4xx`, or malformed payload.
  * Bounded `5m` TTL negative cache for `404` (mocked clock): suppresses repeat upstream requests within 5 minutes, retries after expiry, evicts at cap (`2048`), and never caches `5xx`/`429`/network errors.
  * Source-scoped circuit breaker (mocked clock): opens after `3` transient failures or `2` consecutive `429`s, respects `Retry-After` capped at `5m` (default `30s`), short-circuits cache misses to `fetch.bible`, allows `1` half-open probe, resets on success, and ignores client context cancellations.
  * Metadata vs. content `DiskLRU` tier isolation: `{ etag, fetchedAt, body }` envelope persistence across restarts, `books.json` stale-before-`fetch.bible` precedence, rejecting malformed JSON/XML before caching, and chapter writes never evicting `books.json`, `manifest.json`, or `available_translations.json`.
  * Cache-key isolation between `helloao` and `fetch.bible`.
  * Zero book/chapter fetches during `Languages()`, `LookupTranslation()`, and license-filtered catalog listing.
* **Unit & differential tests — `helloao` parser:**
  * Prose, poetry/line breaks, headings (`KeySectionHeadings=false` vs. `true`), psalm superscriptions (`hebrew_subtitle`), footnotes stripped, verse-range slicing (`VerseFrom`/`VerseTo`, open bounds, out-of-order chapters, `RangeIndices` stability, `ErrChapterNotFound` on empty slice).
  * **Differential parity fixtures:** commit small static fixtures from matching chapters (e.g., `eng_bsb` Genesis 1, Psalm 3, Matthew 5, 3 John 1) from both `helloao` JSON and `fetch.bible` USX 3.0 XML and assert structural equivalence (block kinds, verse annotations, heading/superscription playability, whitespace-collapsed, Unicode NFC-normalized text).
  * **Deuterocanonical fixture test:** commit a static `helloao` fixture for at least one deuterocanonical chapter (e.g., Sirach, Wisdom, or Tobit) and verify block/verse/heading parsing.
* **Server tests — `internal/server`:**
  * Deuterocanonical book availability in Catholic/Orthodox outlines, `/v1/browse?node=<trID>`, and RCL reading-plan content (`handlePlanContent`) when served by `helloao`.
  * Regular `/v1/content` serving chapter JSON without fetching `books.json`.
  * Fallback behavior when `helloao` returns `503` or `429` and `fetch.bible` succeeds; `503` when fallback `fetch.bible` returns `404`; no fallback on `404`, non-`429` `4xx`, or malformed JSON (cache eviction + `502`).
  * `helloao`-only translations without `_` in their ID (e.g., `engwebp`) and missing `Year` (`0`) appear properly in default `/v1/browse` and `/v1/search`, with zero book/chapter fetches during root/language `/v1/browse` and `/v1/search`.
  * `/v1/help` attribution includes both sources in `"en"` and `"es"`.
* **Required checks:**
  ```sh
  make hygiene && make lint && make test && make build
  ```

## Edge Cases & Risks

* **`numberOfBooks` cap in `helloao` manifest:** See Decision 4; always use `/api/{id}/books.json` for canon or reading-plan availability.
* **`DiskLRU` restart behavior:** `cache.NewDiskLRU` does not pre-scan existing disk files on restart, so pre-restart disk usage is untracked until files are accessed or re-written.
* **Chapter/verse structure differences:** Some `helloao` translations may emit slightly different heading placement, `hebrew_subtitle` markers, or inline note formats compared to USX 3.0; differential and deuterocanonical fixture tests cover the sampled chapters, while format variations in untested translations remain possible.
* **License changes or `null` entries:** Re-verify `helloao`'s `license` field mapping if upstream adds new enum values (pointer parsing fails closed on missing/unrecognized values).
* **Promoted list:** Review `internal/config/promoted.json` to ensure any newly available Catholic/deuterocanonical editions (e.g., `eng_weu`, `eng_webc`, `eng_kja`) are ranked as intended.

## Reference & Verified API Samples

* **API documentation:** <https://bible.helloao.org/docs/reference/>
* **56-chapter live audit (2026-12-31, 0 errors, 2,322 verses):**
  * Translations audited: `BSB`, `eng_webu`, `spa_onbv`, `spa_r09` across Law (`GEN/1`, `EXO/15`), Prophets (`ISA/53`, `DAN/3`), Psalms (`PSA/3`, `PSA/119`), Proverbs (`PRO/3`), Gospels (`MAT/5`, `JHN/8`), Epistles (`ROM/8`, `3JN/1`), and Revelation (`REV/1`), plus deuterocanonical (`eng_weu` `WIS/1`, `SIR/1`, `TOB/1`, `PSA/119`; `eng_kja` `WIS/1`, `SIR/1`) and RTL Hebrew (`heb_wlc` `GEN/1`, `PSA/3`).
  * Top-level `chapter.content` item types (exhaustive across all 56 chapters):
    * `heading`: `["content", "type"]` (inline entries strictly `string`).
    * `hebrew_subtitle`: `["content", "type"]` (observed in `eng_webu` `PSA/3`, `PSA/119`; `spa_onbv` `PSA/3`; `eng_weu` `PSA/119` — e.g. `{ "type": "hebrew_subtitle", "content": ["ALEPH"] }`).
    * `line_break`: `["paragraph", "type"]` (`paragraph` values observed: `"p"`, `"m"`).
    * `verse`: `["content", "number", "type"]` (`number` was `int` in all 2,322 verses; decode defensively for potential string ranges in untested translations).
  * Inline object key signatures inside `verse.content` (exhaustive across all 56 chapters):
    * `["descriptive", "text"]` (`descriptive: true`) — seen in `BSB`, `eng_webu`, `eng_weu`
    * `["lineBreak"]` (`lineBreak: true`) — seen in `BSB`, `eng_webu`, `eng_weu`
    * `["lineBreak", "paragraph"]` (`lineBreak: true`, `paragraph: "p"`) — seen in `BSB`, `eng_webu`, `spa_onbv`
    * `["noteId"]` — seen in `BSB`, `eng_webu`, `eng_weu`, `spa_onbv`
    * `["poem", "text"]` (`poem: 1 | 2`) — seen in `BSB`, `eng_webu`, `eng_weu`
    * `["poem", "text", "wordsOfJesus"]` (`poem: 1 | 2`, `wordsOfJesus: true`) — seen in `BSB`, `eng_webu`
    * `["text", "wordsOfJesus"]` (`wordsOfJesus: true`) — seen in `BSB`, `eng_webu`, `spa_onbv`
  * Footnotes (`chapter.footnotes[]`): strictly `["caller", "noteId", "reference", "text"]`.
  * **Notable cross-translation differences:** `BSB` encodes psalm superscriptions inline with `descriptive: true` inside verse 1, whereas `eng_webu`, `spa_onbv`, and `eng_weu` emit top-level `type: "hebrew_subtitle"` (and `eng_webu`/`eng_weu` also emit `descriptive: true` elsewhere). `spa_r09` and `heb_wlc` emit simpler prose (`verse` strings + `line_break`) with no footnotes, `wordsOfJesus`, `poem`, or `descriptive` markers.
* **Sample snapshots verified 2026-12-31:**
  * `/api/available_translations.json` — top-level `translations[]` array; license object uses `publicDomain: bool`, `copyleft: bool`, `attribution`/`commercialUse`/`derivatives` (`"required"|"not-required"` / `"allowed"|"not-allowed"`), or `null`.
  * `/api/BSB/books.json` — single `books[]` entry:
    ```json
    {
      "id": "GEN",
      "name": "Genesis",
      "commonName": "Genesis",
      "shortName": "GEN",
      "title": "Genesis",
      "order": 1,
      "firstChapterNumber": 1,
      "lastChapterNumber": 50,
      "numberOfChapters": 50,
      "totalNumberOfVerses": 1533
    }
    ```
  * `/api/BSB/3JN/1.json` — prose with heading, paragraph `line_break`, and inline `lineBreak` (plus `chapter.footnotes[]` with `noteId`):
    ```json
    [
      { "type": "heading", "content": ["A Greeting from the Elder"] },
      { "type": "line_break", "paragraph": "p" },
      {
        "type": "verse",
        "number": 1,
        "content": ["The elder,", { "lineBreak": true, "paragraph": "p" }, "To the beloved Gaius, whom I love in the truth:"]
      }
    ]
    ```
  * `/api/BSB/PSA/3.json` — heading, inline `descriptive: true` superscription inside verse 1, poetry `poem: 1|2`, and inline `noteId` footnote marker:
    ```json
    [
      { "type": "heading", "content": ["Deliver Me, O LORD!"] },
      {
        "type": "verse",
        "number": 1,
        "content": [
          { "text": "A Psalm of David, when he fled from his son Absalom.", "descriptive": true },
          { "lineBreak": true },
          { "text": "O LORD, how my foes have increased!", "poem": 1 },
          { "text": "How many rise up against me!", "poem": 2 }
        ]
      },
      {
        "type": "verse",
        "number": 2,
        "content": [
          { "text": "Many say of me,", "poem": 1 },
          { "text": "“God will not deliver him.”", "poem": 2 },
          "Selah",
          { "noteId": 5 }
        ]
      }
    ]
    ```
  * `/api/eng_dra/WIS/1.json` — deuterocanonical prose chapter (`line_break` + `verse` items with plain string `content`).

## Rollout Order

1. Add `Source` interface, `ErrMalformedContent`, `TranslationIDRe`, `helloao` client, license mappers, two-tier cache integration, negative cache, circuit breaker, and merged `Registry` (`internal/upstream`).
2. Add `helloao` JSON parser + differential and deuterocanonical parity tests (`internal/usx`).
3. Wire config env vars and fallback logic into `internal/config`, `internal/server`, and `cmd/longmorse-bible`.
4. Update `/v1/help` attribution (`en` + `es`), `deploy/podman-compose.yml`, and `docs/self-hosting/README.md` (including the `10000` content / `2000` metadata cache caps).
5. Run full `make hygiene && make lint && make test && make build` and spot-check Catholic/Orthodox outlines and RCL deuterocanonical readings in the UI.
