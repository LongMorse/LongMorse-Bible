# Plan: Non-Sequential Reading Plans

*   **Status:** Proposed — Future
*   **Date:** 2026-12-28
*   **Related Design:** [LongMorse-Bible Design Document (`fetch.bible` MVP)](../designs/longmorse-bible.md)
*   **Specific Plans:**
    *   [Five Day Bible Reading Schedule (2027)](./reading-plan-five-day.md) — 52 weeks × 5 days, chronological OT + spaced Gospels, whole-chapter readings.
    *   [Revised Common Lectionary (RCL)](./reading-plan-rcl.md) — 3-year liturgical cycle (Years A/B/C), partial verse ranges, optional complementary/semi-continuous tracks.

--------------------------------------------------------------------------------

## Overview

The `fetch.bible` MVP exposes sequential book/chapter outlines. This plan defines the shared architecture for **non-sequential reading plans**, where each **day or liturgical occasion** is a `group` containing one playable `unit` per **passage** in scheduled reading order, and `LongMorse`'s auto-advance setting controls moving forward automatically between passages (stopping at parent `group` boundaries).

Contract terms used below (`Work`, `on-demand`, `libraryEntry`, `workRef`, `canonicalWorkId`, `canonicalUnitKey`, `LongMorseDocument`, `warnings[]`, and `visual-only` annotation runs) follow the [LongMorse-Bible Design Document](../designs/longmorse-bible.md) and the LongMorse Plugin Contract v1. Plan titles and labels are English-only in v1; `GET /v1/help` attributions are localized in English and Spanish.

## Goals & Non-Goals

*   **Goals:** Static embedded reading plans, lazy per-book fetching (zero upstream book requests during browse/search/outline), exact scheduled reading order, 3-level top-bar navigation (`topBarNavDepth: 3`), per-Work track/display toggles, and cross-translation alignment via `canonicalWorkId` / `canonicalUnitKey`.
*   **Non-goals (v1):** Progress checkmarks or completion sync, custom user-defined plans, notifications/reminders, liturgical computus / "today's reading" highlighting, runtime fetching of external schedule feeds, or localized plan titles beyond English.

## Shared Data Model

Reading plans are stored as static, embedded JSON data (no external runtime fetches) keyed by plan ID:

```go
type ReadingPlan struct {
    ID          string        // e.g., "five-day-2027", "rcl"
    Title       string        // display title
    Attribution string        // short credit line for /v1/help and UI
    SourceURL   string        // link to upstream schedule source
    Sections    []PlanSection // ordered outer groups (Weeks or Liturgical Seasons)
}

type PlanSection struct {
    ID      string      // flat slug, e.g., "w01" or "advent"
    Title   string      // e.g., "Week 1 (Jan 3–9)" or "Advent"
    Entries []PlanEntry // ordered day/occasion groups
}

type PassageRef struct {
    Book      string // lowercase 3-letter USX (Unified Scripture XML) / USFM (Unified Scripture Format Markers) code (e.g., "gen", "psa", "mrk")
    Chapter   int
    VerseFrom int    // 0 means start of chapter
    VerseTo   int    // 0 means end of chapter
    Optional  bool   // true for optional bracketed verse ranges (e.g., RCL "[5:13-16]")
}

type PlanReading struct {
    ID     string       // stable flat slug within the entry, no "/" (e.g., "gen-1-2", "first", "psalm", "gospel")
    Title  string       // display title (e.g., "Genesis 1–2", "John 1:43–2:11", "Psalm 118:1–2, 14–24")
    Label  string       // optional liturgical label (e.g., "First Reading", "Gospel")
    Tracks []string     // optional track filter (empty = all tracks; e.g., ["semi-continuous"] or ["complementary"])
    Ranges []PassageRef // one or more per-chapter/verse slices sharing the same Book, assembled into this single unit
}

type PlanEntry struct {
    ID       string        // flat slug within plan, no "/" (e.g., "w01-d1" or "a-advent-1")
    Title    string        // display title (e.g., "Day 1" or "First Sunday of Advent")
    DateHint string        // optional per-day calendar label (e.g., "2027-01-03" or "Jan 3")
    IsDaily  bool          // true for optional weekday/daily entries (e.g., RCL daily readings)
    Readings []PlanReading // ordered exactly as they must be read; each PlanReading is one unit
}
```

### Key Design Properties

*   **Exact reading order preserved:** Passages are **never** re-sorted into canonical book order. If a plan schedules Chronicles before Kings, or `Jer 27, 28, 29, 24`, or `Ps 51, 32`, the assembler emits them in that exact order.
*   **Whole-chapter and verse-range support:** Whole-chapter plans (like Five Day Bible Reading) leave `VerseFrom = 0, VerseTo = 0`. Lectionary plans (like RCL) populate `VerseFrom`/`VerseTo` for partial-chapter slices and multi-chapter ranges.
*   **Multiple tracks per plan:** Plans expose alternate tracks (Five Day's Full Bible vs. NT-only; RCL's Semi-Continuous vs. Complementary OT readings; RCL's daily readings toggle; RCL's `includeOptionalVerses` toggle) as per-Work source settings — depends on [per-work-source-settings.md](https://github.com/LongMorse/LongMorse/blob/main/docs/plans/per-work-source-settings.md), using `visibleForWork: { canonicalWorkId: "reading-plan/<planId>" }`, `affectsOutline: true` for `full`/`nt`, `showDailyReadings`, and `otTrack`, and `affectsOutline: false` for `includeOptionalVerses`.
*   **Stable `<readingId>` across tracks and edits:** Each `PlanReading` carries an explicit flat string `ID` (unique within its `PlanEntry`, no `/`), such as `gen-1-2`, `psa-19`, `mrk-1` in Five Day or `first`, `psalm`, `second`, `gospel` in RCL. Toggling tracks or inserting/removing a sibling reading never shifts `unitId` or `canonicalUnitKey` for unchanged readings.

## Core Dependencies

This feature depends on two planned additive capabilities in `LongMorse` (both must be finalized and implemented in `LongMorse` before reading-plans implementation begins here):

*   **3-level top-bar navigation (`topBarNavDepth: 3`):** [top-bar-nav-depth-3.md](https://github.com/LongMorse/LongMorse/blob/main/docs/plans/top-bar-nav-depth-3.md) — allows `outerGroup → group → unit` dropdowns in the player top bar, wrapping onto a second line on narrow phones.
*   **Per-Work source settings:** [per-work-source-settings.md](https://github.com/LongMorse/LongMorse/blob/main/docs/plans/per-work-source-settings.md) — scopes plan-specific toggles (such as daily readings or OT/NT tracks) to reading-plan Works without leaking them onto sequential Bible reading, and refreshes cached `on-demand` outlines when outline-affecting settings change.

## Navigation Examples

These examples illustrate how reading plans appear in `LongMorse`'s existing UI (**Sources → Browse**, **Library**, **Location Picker**, and **Player Top Bar**). Additional reading plans can be added later following the same pattern.

### In Sources → Browse (zero upstream book fetches)

```text
Reading Plans
├── Five Day Bible Reading (2027)
│   └── English → World English Bible (Updated)   [Add]
└── Revised Common Lectionary
    └── English → World English Bible (Updated)   [Add]
```

Each `(plan, translation)` pair is an `on-demand` Work. Adding the same plan in a second translation (e.g., `WEBP` — *World English Bible (Updated)* — and `BSB` — *Berean Standard Bible* — or English and Spanish) groups them in the **Edition Switcher** via `canonicalWorkId: "reading-plan/<planId>"`.

### Example 1: Five Day Bible Reading (2027)

*   Each day is a `group`; each scheduled passage inside that day is a playable `unit` (`one unit per passage`).
*   With auto-advance enabled, playback moves through the day's passages (`Gen 1–2` → `Ps 19` → `Mrk 1`) and stops at the end of the day group boundary.
*   Exact scheduled order is always preserved (e.g., Chronicles before Kings, `Jer 27, 28, 29, 24`, `Ps 51, 32`).

```text
Five Day Bible Reading (2027)  [WEBP]
├── Week 1 (Jan 3–9)
│   ├── Day 1
│   │   ├── Genesis 1–2          (unit)
│   │   ├── Psalm 19             (unit)
│   │   └── Mark 1               (unit)
│   ├── Day 2
│   │   ├── Genesis 3–5          (unit)
│   │   └── Mark 2               (unit)
│   └── ... (Days 3–5)
└── ... (Weeks 2–52)
```

### Example 2: Revised Common Lectionary (Combined Years A/B/C, Sunday, Festival & Daily)

*   All three years are **one unified Work** (`canonicalWorkId: "reading-plan/rcl"`) so a single listening thread flows from Year A → Year B → Year C without adding a 4th navigation level.
*   Level 1 combines Season and Year with the year as a suffix (e.g., `"Advent (A)"`, `"Christmas (A)"`, …, `"Ordinary Time (A)"`, `"Advent (B)"`, …, `"Ordinary Time (C)"`), so narrow-screen ellipsis clips the rarely changing year rather than the season.
*   Per-Work `settingsSchema` toggles control **daily (weekday) readings** (`IsDaily`) and **Ordinary Time OT track** (`semi-continuous` vs. `complementary`).
*   Each Sunday, festival, or weekday is a `group`; each reading (First Reading, Psalm, Second Reading, Gospel) is a playable `unit` in liturgical order.

```text
Revised Common Lectionary  [WEBP]  (Settings → Source: Show daily readings, OT track, Include optional verses)
├── Advent (A)
│   ├── First Sunday of Advent
│   │   ├── Isaiah 2:1–5         (unit — First Reading)
│   │   ├── Psalm 122            (unit — Psalm)
│   │   ├── Romans 13:11–14      (unit — Second Reading)
│   │   └── Matthew 24:36–44     (unit — Gospel)
│   ├── Thursday after Advent 1  (shown when daily readings toggle is on)
│   │   ├── Psalm 122            (unit)
│   │   ├── Daniel 9:15–19       (unit)
│   │   └── James 4:1–10         (unit)
│   └── ...
├── Christmas (A)
├── Epiphany (A)
├── Lent (A)
├── Holy Week (A)
├── Easter (A)
├── Ordinary Time (A)
├── Advent (B)
└── ... (through Ordinary Time (C))
```

## Plugin Contract v1 Mapping (With Additive Core Extensions)

Reading plans use the existing `/v1/*` contract together with the two additive core extensions listed in **Core Dependencies** above:

*   **`GET /v1/browse`:** Add a top-level **Reading Plans** group alongside language groups using explicit node ID grammar:
    *   `plans` → lists available plans (`plan:<planId>`).
    *   `plan:<planId>` → lists language groups (`plan:<planId>/lang:<iso3>`).
    *   `plan:<planId>/lang:<iso3>` → lists non-obsolete allowed translations as `on-demand` `Work` entries (`libraryEntry: true`, `workRef: "plan/<planId>/<translationId>"`), plus `plan:<planId>/obsolete:<iso3>` for older/niche translations.
*   **`GET /v1/outline/{workRef}`:** Validates the 3-segment `plan/<planId>/<translationId>` path (regex-checked `<planId>`, `<translationId>` in the license-filtered manifest; `400` on invalid syntax, `404` when unknown) and returns the plan's 3-level hierarchy (`topBarNavDepth: 3`: weeks/seasons → day/occasion `group` → individual passage `unit`s; depends on [top-bar-nav-depth-3.md](https://github.com/LongMorse/LongMorse/blob/main/docs/plans/top-bar-nav-depth-3.md)) directly from embedded plan JSON with **zero upstream book fetches**.
    *   `unitId`: fixed 5-segment path `plan/<planId>/<translationId>/<entryId>/<readingId>` (flat `entryId` and `readingId` with no `/`).
    *   `canonicalWorkId`: e.g., `reading-plan/<planId>` (so switching translations within the same reading plan stays on the same reading via `canonicalUnitKey: "<entryId>/<readingId>"`).
*   **`GET /v1/content/{unitId}`:**
    1. Validates the 5-segment path (`400` on malformed syntax; `404` when plan, translation, entry, or `readingId` is unknown).
    2. Resolves `(entryId, readingId)` to its `PlanReading` and ordered per-chapter `Ranges []PassageRef` (a multi-chapter or discontiguous reading like `John 1:43–2:11` or `Psalm 118:1–2, 14–24` stays one unit).
    3. Fetches only the single book needed via `upstream.GetBookUSX` (using the disk LRU cache).
    4. Assembles the reading's `Ranges` into a `LongMorseDocument` with a display/announcement header derived from `PlanReading.Title`.
    5. Assigns deterministic `blockId` values from `(entryId, readingId, rangeIndex, localBlockCounter)` so toggling an optional `PassageRef` never shifts `blockId`s for surrounding non-optional ranges.

## Edge Cases & Rules

*   **Lazy fetching only:** `/v1/browse`, `/v1/search`, and `/v1/outline` **never** fetch upstream USX books. Only opening a specific reading fetches the book needed for that unit.
*   **Missing books in a translation:** Check each unit's book code against the translation's `books_ot` / `books_nt` from the cached `manifest.json` during `/v1/outline` (zero upstream book fetches). **Keep** missing-book units in `/v1/outline` (annotated with an unavailable subtitle/marker so `canonicalUnitKey` alignment stays intact across 66- and 73-book translations). On `/v1/content`, when a book is absent from `manifest.json` or upstream returns `404` (or a versification difference yields an empty verse slice), return a valid `LongMorseDocument` with `warnings[]` populated and a single `heading` block containing a `visual-only` annotation run with non-hideable `annotationType: "notice"` (never `annotationType: "heading"`, which `showSectionHeadings: false` hides; never `text` runs, so the Morse player does not transmit error text; and never `404`), preserving auto-advance through the rest of the day/occasion. Transient upstream `502`/`503` errors must still return `502`/`503` and must never be cached as missing.
*   **Verse-range slicing (`internal/usx/parser.go`):** Currently ignores `VerseFrom`/`VerseTo` and resets `blockCounter` to `0` inside `parseChapterBlocks`. When implementing reading plans, extend it to:
    1. Track `<verse eid="..."/>` boundaries so text outside the requested range never leaks in.
    2. Match overlapping numeric milestone ranges (e.g., `<verse number="13-15">` overlaps `VerseFrom: 14, VerseTo: 16`).
    3. Buffer section headings (`s`, `s1`–`s3`) and emit them only when an included verse follows inside the same range, following [section-heading-playability.md](./section-heading-playability.md) (default `visual-only`; separate commit ahead of reading plans).
    4. Preserve Psalm superscriptions (`<para style="d">`, e.g., *"A Psalm of David"*) at the start of a Psalm as `visual-only` (displayed, not keyed; future per-Work setting can optionally key them).
    5. Handle sub-verse letters (`1a`, `1b`) by including the full containing verse and appending a warning in `warnings[]`.
    6. Key `blockId` values from `(entryId, readingId, rangeIndex, localBlockCounter)` so discontiguous verses in the same chapter never emit duplicate `blockId`s and toggling an optional `PassageRef` never shifts surrounding `blockId`s.
*   **Browse & Search filtering:** Translation lists under Reading Plans reuse the existing license allowlist, non-obsolete default filter (*Older & niche translations* group), and promoted ordering (`internal/config/promoted.json`). `GET /v1/search` matches reading-plan metadata only (plan title/ID) and never fetches upstream books.
*   **Attribution in `GET /v1/help`:** Add English and Spanish (the plugin's currently supported UI languages) attribution entries to `GET /v1/help` crediting Lower Light Publications / Five Day Bible Reading Program and Vanderbilt Divinity Library Revised Common Lectionary in the reading-plans release.
*   **Calendar / date handling:** RCL entries omit years from `entryId` (`a-advent-1`, `a-advent-1-thu`). Five Day uses a year-scoped plan ID from the start (`five-day-2027`, with future annual editions as `five-day-2028`, etc.), with calendar dates stored as display metadata only.

## Alternatives Considered

*   **Flattening to `topBarNavDepth: 2` (rejected):** Squeezing `Week N, Day M (date)` into a 2-level `<select>` produces 260 entries whose leading context ellipsizes on phones; adding `topBarNavDepth: 3` keeps all three levels clear with a second row on narrow viewports.
*   **Three separate RCL Year Works vs. one unified `rcl` Work (rejected):** Separate Year A/B/C Works prevent a single listening thread from advancing across the liturgical year boundary; combining Season + Year as `"Advent (A)"`..`"Ordinary Time (C)"` keeps one continuous thread at depth 3.
*   **One `unit` per day/occasion with concatenated passages (rejected):** Concatenating 3–5 books into one unit prevents jumping directly to a single reading and forces fetching multiple books up front. One `unit` per `PlanReading` leverages `LongMorse`'s auto-advance (which stops at the parent day/occasion group boundary) and fetches only one book per opened unit.
*   **Runtime fetching of external schedule feeds (rejected):** Adds upstream availability risk, rate-limit exposure, and parsing fragility for schedules that change at most once a year. Static embedded JSON keeps browse/outline instant and offline-ready.
*   **Separate Browse Works for every track variant (rejected):** Multiplying `five-day-2027-nt`, `rcl-daily`, and `rcl-complementary` entries clutters Browse and Library. Adding `per-work-source-settings.md` keeps tracks clean without leaking toggles onto sequential Bible reading.

## Risks & Mitigations

*   **Silent versification drift across translations:** Static verse ranges assume standard Protestant/NRSV numbering; non-English, Catholic, or Orthodox translations can shift Psalm numbers, Joel 2/3, or Malachi 3/4 silently (yielding wrong verses rather than empty slices). *Mitigation:* Document as a known limitation in v1 and warn in `/v1/help` for non-English or alternate-canon translations. Users will generally prefer a translation matching their tradition, though some traditions may not have freely licensed sources available.
*   **Content cache staleness on `includeOptionalVerses` toggle:** Changing `includeOptionalVerses` (query param `bible.includeOptionalVerses`, `affectsOutline: false`) changes sliced verses without changing `unitId`. *Mitigation:* Vary HTTP `ETag`/cache headers and client request keys on `bible.includeOptionalVerses`, re-fetch `/v1/content/{unitId}` while online to replace the cached IndexedDB document (since `getLatestDocumentByUnit` has no settings-variant key), and key `blockId` by `(entryId, readingId, rangeIndex, localBlockCounter)` so surrounding non-optional `blockId`s remain stable.
*   **No deuterocanonical books in `fetch.bible`:** Verified that `fetch.bible` includes no deuterocanonical books (even when the underlying translation contains them). When RCL schedules a deuterocanonical reading, `fetch.bible` translations use the missing-book placeholder (`warnings[]` + `visual-only` annotation run) so auto-advance continues; future providers carrying deuterocanonical books will serve those readings normally.
*   **Unmerged cross-repo links:** Links to `LongMorse` `blob/main/docs/plans/*.md` resolve once those draft plans are merged to `main`.

## Complexity & Scope

*   **Shared reading-plan engine (`internal/plans/` + `internal/usx/` + `internal/server/`):** Medium change — static JSON loader and schema, verse-range slicing in `internal/usx/parser.go`, single-passage unit assembly with display/announcement headers, `/v1/browse` + `/v1/outline` + `/v1/content` routing for `plan/...` IDs, and offline fixture tests covering out-of-order passages, partial verse ranges, single-book-per-reading invariants, track-index stability, missing books, and cross-translation switching via `canonicalUnitKey`.
*   **Implementation phasing:** Both Five Day and RCL are part of the initial user-facing release. Implement in two sequential phases so each layer is verified independently: **Phase 1** builds the shared loader, 3-level nav, lazy per-book fetching, and Five Day (whole chapters); **Phase 2** adds verse-range slicing in `internal/usx/parser.go` and the extracted RCL Year A/B/C schedules.
