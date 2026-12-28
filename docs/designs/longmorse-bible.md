# LongMorse-Bible — Design Document (`fetch.bible` MVP)

*   **Status:** Implemented (`fetch.bible` MVP)
*   **Date:** 2026-12-27
*   **Target Contract:** LongMorse Four-Part Plugin Contract v1 (no core code or schema changes required)
*   **Deferred Plans:** [Non-Sequential Reading Plans](../plans/reading-plans.md)

--------------------------------------------------------------------------------

## Scope

This document defines the **minimum viable `LongMorse-Bible` server plugin**, powered solely by openly licensed translations from [`fetch.bible`](https://fetch.bible/access/manual/).

*   **Pure Go `server plugin`:** Returns ready-to-play `LongMorseDocument` JSON directly (`clientPlugin` omitted). Uses Go stdlib `encoding/xml` to parse USX 3.0 XML without external parser dependencies.
*   **Zero core contract changes:** Ships strictly against existing Contract v1 endpoints and schemas (`PluginManifest`, `SettingsSchema`, `BrowseResponse`, `WorkOutlineResponse`, `LongMorseDocument`, `HelpDocument`).

--------------------------------------------------------------------------------

## 1. Plugin Contract Endpoints (`/v1/*`)

| Endpoint | Purpose |
| :--- | :--- |
| `GET /v1/healthz` | Returns `200 OK` when ready to serve requests. |
| `GET /v1/manifest` | Returns `PluginManifest` (`apiVersion: 1`, `id: "bible"`, `requiresAuthenticatedUser: false`, `capabilities: { browse: true, search: true, localExtensions: [], userCleanup: false, workOutline: true, help: true }`, plus `settingsSchema` for canon selection). Supports `ETag` / `If-None-Match` (`304`). |
| `GET /v1/browse` | Navigates translations grouped by language (honoring `X-LongMorse-Language` priority) and lists each translation as a `libraryEntry: true`, `acquisition: "on-demand"` Work with `editionLabel`, `editionDetail` (year, license, attribution), and `canonicalWorkId: "bible-usx"`. Also supports drilling into `?node=<trID>` (books) and `?node=<trID>/<book>` (chapter units with `libraryEntry: false`) with zero upstream book requests. |
| `GET /v1/search` | **Metadata-only search** over the cached `manifest.json` translations (name, abbreviation, language code) and static book titles/codes. Never fetches book XML upstream during search, preventing cold-cache fan-out and keeping latency predictable. |
| `GET /v1/outline/{workRef...}` | Returns `WorkOutlineResponse` ordering the translation's available books according to the selected canonical book table (groups = books, units = chapters) with **zero upstream book requests** (uses exact chapters from cached USX when already on disk, otherwise static `canon.ChapterCount`). `nodeId` values are globally unique across the plugin (e.g., `<translationId>/<book>/<chapter>`). Unknown `workRef` formats passing `validateRef` return `404`. |
| `GET /v1/content/{unitId...}` | Fetches (or reads from whole-book LRU disk cache) the translation's USX 3.0 book file, slices the requested chapter via the passage-list document assembler, and returns `Content-Type: application/vnd.longmorse.doc+json` (`LongMorseDocument` `schemaVersion: 1`). |
| `GET /v1/help` | Serves compiled static `HelpDocument` JSON (`<= 64 KB`, `ETag`/`304`) with **Usage** and **Copyright & Attribution** sections covering `fetch.bible` and supported open/CC licenses. |

### `settingsSchema` (MVP)

*   `canon`: `enum`, `scope: "thread"`, default `"protestant"`, options:
    *   `"protestant"` — Protestant (66 books)
    *   `"catholic"` — Catholic (73 books)
    *   `"orthodox-eastern"` — Eastern / Greek Orthodox
    *   `"orthodox-slavonic"` — Slavonic / Russian Orthodox
    *   `"orthodox-ethiopian"` — Ethiopian Orthodox Tewahedo
*   `showVerseNumbers`: `boolean`, `scope: "global"`, `default: true`, `presentation: { annotationType: "verse", whenFalse: "hide" }`.
*   `showSectionHeadings`: `boolean`, `scope: "global"`, `default: true`, `presentation: { annotationType: "heading", whenFalse: "hide" }`.

--------------------------------------------------------------------------------

## 2. `fetch.bible` Upstream Contract

### Live-Verified Facts
*   **Manifest URL:** `https://v1.fetch.bible/bibles/manifest.json` (`HTTP/2 200`, `~789 KB`, returns `ETag` and `Last-Modified`).
    *   Top-level keys observed: `translations`, `languages`, `language2to3`, `languages_most_spoken`, `books_ordered` (**66 Protestant codes only**), `book_names_english`, `licenses`.
    *   Each translation entry includes `name.{local,local_abbrev,english,english_abbrev}`, `year`, `direction`, `copyright.{licenses,attribution,attribution_url}`, `books_ot`, and `books_nt`.
*   **Deuterocanonical availability:** `fetch.bible` contains no deuterocanonical books (even when an underlying source translation includes them).
*   **Book URL (USX 3.0 XML):** `https://v1.fetch.bible/bibles/{id}/usx/{book}.usx` where `{book}` is a **lowercase** 3-letter USX/USFM code (e.g., `gen`, `jhn`, `3jn`).
*   **Sample verified structure (`eng_bsb`, `3jn.usx`):**
    *   `<usx version="3.0">` root element
    *   `<chapter number="1" style="c" sid="3JN 1" />` milestones
    *   `<para style="s1">...</para>` section headings, `<para style="p">...</para>` prose, `<para style="r">...</para>` cross-references
    *   `<verse number="1" style="v" sid="3JN 1:1" />` ... `<verse eid="3JN 1:1" />` milestones
    *   `<char style="w" strong="G03588">The</char>` inline tags whose inner text is extracted directly

### `[⚠️ UNVERIFIED]` External Assumptions
*   `[⚠️ UNVERIFIED]` Whether **every** translation listed in `manifest.json` serves `/usx/{book}.usx` (or if some expose only `usfm`/`html`/`txt`).
*   `[⚠️ UNVERIFIED]` Whether `fetch.bible`'s CDN enforces undisclosed rate limits or returns unexpected cache-control headers on bulk fetches.

### Allowed Open/CC Licenses
Only translations whose `copyright.licenses` entries are all in this allowlist are exposed in MVP:
*   `public`
*   `cc-by`
*   `cc-by-sa`
*   `cc-by-nc`
*   `cc-by-nc-sa`
*   `cc-by-nd`
*   `cc-by-nc-nd`

Translations with missing, empty, unrecognized, or custom non-string license entries are excluded from `/v1/browse`, `/v1/search`, and `/v1/outline`. On the live `manifest.json`, 7 translations (`amh_amh`, `cop_shc`, `eng_leb`, `eng_net`, `nld_nbg`, `spa_rvg`, `swe_fol`) represent `copyright.licenses[].license` as a JSON object rather than a string ID; `LicenseEntry.UnmarshalJSON` tolerates those objects without failing manifest parsing so `AllLicensesAllowed` cleanly filters them out.

### Default Non-Obsolete Filter & Promoted Translation Ordering

*   **Non-obsolete default filter (per language):** Match the `"Hide obsolete"` behavior of `https://fetch.bible/content/bibles/` by default — exclude translations tagged `"niche"` or `"archaic"`, or older than `year < 1997`. On the live `manifest.json`, this yields exactly 10 English translations (`eng_ev`, `eng_msb`, `eng_bsb`, `eng_fbv`, `eng_lsv`, `eng_leb`, `eng_net`, `eng_web`, `eng_webb`, `eng_webu`). Older, `"niche"`, or `"archaic"` translations remain accessible behind an optional browse group (or setting toggle) rather than cluttering the default list.
*   **Explicit promoted list as data:** Maintain an editable data table (for example, an embedded JSON file or static Go map) keyed by 3-letter ISO 639-3 language code listing promoted listenable translation IDs in display order (starting with English and Spanish):
    ```json
    {
      "eng": ["eng_webu", "eng_bsb"],
      "spa": ["spa_bib"]
    }
    ```
    Promoted translations appear first at the top of that language's `/v1/browse` and `/v1/search` results (in the listed order). Remaining non-obsolete translations follow deterministically (`recommended` tag first, then descending `year`, then English/local title). Updating promotion order requires editing data only—no code changes.

--------------------------------------------------------------------------------

## 3. Canonical Book Ordering Tables

Because `fetch.bible`'s `books_ordered` lists only the 66 Protestant books, `LongMorse-Bible` maintains explicit static ordering tables keyed by lowercase 3-letter USX/USFM codes for each tradition:

1.  **Protestant** (`protestant`): 66 books (OT 39 + NT 27).
2.  **Catholic** (`catholic`): 73 books (including deuterocanonical books in Catholic order).
3.  **Eastern / Greek Orthodox** (`orthodox-eastern`): Greek/Septuagint ordering including books such as `1es`, `3ma`, `4ma`, `man`, `ps2`.
4.  **Slavonic / Russian Orthodox** (`orthodox-slavonic`): Slavonic/Synodal ordering including `1es`, `2es`, `3ma`, `man`, `ps2`.
5.  **Ethiopian Orthodox Tewahedo** (`orthodox-ethiopian`): Separate table covering the broader Ethiopian canon where present in USX/USFM translations.

**Intersection rules:**
*   For a given `(translation, canon)`, emit only books present in that translation's `books_ot` / `books_nt` (never invent missing books).
*   Any valid 3-letter book code present in the translation but absent from the selected canon table is appended deterministically inside an `"Additional Books"` group.
*   If the resulting intersection is empty, return HTTP `404`.

--------------------------------------------------------------------------------

## 4. Document Assembler & USX 3.0 Parsing

To keep future [Non-Sequential Reading Plans](../plans/reading-plans.md) additive without re-architecting, the internal assembler accepts an **ordered slice of passage references**:

```go
type PassageRef struct {
    Book      string // lowercase 3-letter USX/USFM code
    Chapter   int
    VerseFrom int    // 0 means start of chapter
    VerseTo   int    // 0 means end of chapter
}
```

In the MVP, each chapter unit passes a single-element slice `[]PassageRef{{Book: book, Chapter: ch}}`.

### USX 3.0 Mapping & Edge Cases
*   **`<chapter number="N" style="c" sid="..." />`:** Tracks active chapter. Content before chapter 1 (book introductions) is skipped in MVP chapter units; non-numeric or missing chapter numbers return `404`.
*   **`<para style="...">`:**
    *   `s`, `s1`, `s2`, `s3` → `heading` block with annotation (`annotationType: "heading"`).
    *   `p`, `m`, `pi`, `pc` → `prose` block.
    *   `q`, `q1`, `q2`, `q3` → `poetry` block (preserving indented poetic lines).
    *   `r`, `mr`, `sr` (cross-reference headers) and `f`/`x` footnotes → skipped or emitted only as non-keyed metadata (no raw markup leakage).
*   **`<verse number="..." sid="..." />` ... `<verse eid="..." />`:** Milestones may span multiple `<para>` blocks. Track the active verse number across paragraph boundaries; handle verse ranges (e.g., `1-2`) verbatim as the annotation label (`annotationType: "verse"`, `playability: "visual-only"`).
*   **Malformed XML:** Return `502 Bad Gateway` (do not emit truncated documents) and evict corrupt entries from the disk cache.
*   **Deterministic `blockId`:** Assigned sequentially from `(book, chapter, blockCounter)` so offsets stay reproducible.

--------------------------------------------------------------------------------

## 5. Failure Modes, Caching & Input Validation

### Upstream HTTP & Timeouts
*   Respectful `User-Agent` identifying `LongMorse-Bible` and pointing to the repository.
*   Timeouts: `10s` for `manifest.json`, `30s` for whole-book USX XML fetches.
*   No `3xx` redirect surprises outside HTTPS allowlist (`v1.fetch.bible` only).
*   Transient `429` / `5xx` errors: honor `Retry-After` up to 1 bounded retry within request timeout; otherwise return `503` (or `502` on upstream protocol/XML failure) and `404` on upstream `404`.

### Bounded Whole-Book LRU Disk Cache & `singleflight`
*   **Manifest cache:** TTL `24h`, revalidated with `If-None-Match` (`ETag`) only when a parsed manifest is already held in memory. `manifest`, `manifestETag`, and `manifestAt` are updated together inside `singleflight` only after JSON parsing succeeds, and `304` without a cached manifest returns `ErrUnavailable` rather than `(nil, nil)`. Serves last-known-good manifest (with a warning log) on transient upstream error.
*   **Whole-book cache:** Bounded LRU disk cache (configurable cap, e.g., `256 MB` / `500` book files). Entries written atomically via temp file + rename to prevent partial reads.
*   **Corrupt or unreadable entries:** Evict and re-fetch once; on disk-full/permission errors, log warning and stream in-memory without crashing.
*   **`singleflight` isolation:** Wrap upstream fetches in a detached context bounded by the upstream timeout so one canceled client request never aborts a shared download for other callers.

### Strict Input Validation
*   Validate `{id}` (translation ID) strictly against `^[a-z0-9][a-z0-9_-]{0,63}$` and require membership in the cached, license-filtered manifest.
*   Validate `{book}` strictly against `^[a-z0-9]{3}$` and require presence in the translation's books.
*   Validate `{workRef}` and `{unitId}` against empty segments, `..`, backslashes, leading `/`, and control characters (`400 Bad Request` on invalid format, `404` when not found) before constructing any upstream URL or cache path.

--------------------------------------------------------------------------------

## 6. Attribution & Copyright (MVP)

*   `GET /v1/help` provides a static **Copyright & Attribution** section documenting the `fetch.bible` source, all seven allowed open/CC license definitions, and a note directing users to each translation's `editionDetail` metadata in **Sources**.
*   Dynamic per-Work/per-Document inline citations (for future plugins requiring linked per-version copyright pages) are tracked separately in `LongMorse`'s `docs/designs/help-and-documentation.md`.

--------------------------------------------------------------------------------

## 7. Test & Conformance Strategy

Implemented checks:
*   **Unit tests (offline):**
    *   USX 3.0 parser fixture tests covering prose, poetry, section headings, Strong's `<char>` tags, cross-paragraph verse milestones, verse ranges (`1-2`), intros/chapter `0`, and malformed XML (`internal/usx`).
    *   Canonical ordering tests covering all five tables (Protestant, Catholic, Eastern/Greek Orthodox, Slavonic/Russian Orthodox, Ethiopian Orthodox Tewahedo), unknown codes → `"Additional Books"`, and empty intersection → `404` (`internal/canon`).
    *   Upstream manifest tests covering custom-object `license` entries, `304` with empty cache, concurrent cold bursts, and TTL refresh with `304` (`internal/upstream`).
    *   Disk LRU cache tests covering eviction and atomic writes (`internal/cache`), config/license/obsolete tests (`internal/config`), and server endpoint/filtering/promoted-order/traversal tests (`internal/server`).
*   **Contract conformance:** `go run ./cmd/longmorse-tck -url http://127.0.0.1:8084` (from sibling `LongMorse`) passes (`healthz`, `manifest`, `browse`, `outline`, `search`, `content`, `help`).

--------------------------------------------------------------------------------

## 8. Repository Automation

Implemented following `LongMorse/docs/plugins/authoring-guide.md` Step 5:
*   `Makefile` targets: `hygiene`, `lint`, `test`, `build`, `container`, `clean`.
*   `.github/workflows/ci.yml`: `lint-and-hygiene` (`make hygiene`, `gofmt`, `go vet`, `golangci-lint` v2, per-commit PR checks) + `unit-tests` (`go test -race -count=1 -cover ./...`, `make build`).
*   `.github/workflows/release.yml`: static `linux/{amd64,arm64}` binaries + `SHA256SUMS` + GitHub Release on `v*` tags.
*   `.github/workflows/container.yml`: multi-arch (`linux/amd64,linux/arm64`) `ghcr.io` image push on `v*` tags.
