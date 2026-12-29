# Plan: Revised Common Lectionary (RCL)

*   **Status:** Implemented
*   **Date:** 2026-12-28
*   **Parent Plan:** [Non-Sequential Reading Plans](./reading-plans.md)
*   **Credit / Source:** Vanderbilt Divinity Library Revised Common Lectionary — [https://lectionary.library.vanderbilt.edu/](https://lectionary.library.vanderbilt.edu/)

--------------------------------------------------------------------------------

## Overview

The **Revised Common Lectionary** (RCL) is a three-year liturgical cycle (**Year A**, **Year B**, **Year C**) of Sunday and principal festival readings, plus an optional **RCL Daily Lectionary** (Thursday–Saturday leading into Sunday, and Monday–Wednesday reflecting on it).

Unlike the [Five Day Bible Reading Schedule](./reading-plan-five-day.md), RCL readings frequently use **partial verse ranges**, **alternate readings/tracks**, **multi-chapter spans**, and occasional **deuterocanonical/apocryphal passages**.

## Plan Characteristics & Requirements

*   **Three-year cycle in one Work:** Unified as a single `rcl` Work (`canonicalWorkId: "reading-plan/rcl"`) so one listening thread advances from Year A → Year B → Year C without requiring a 4th navigation level (`topBarNavDepth: 3`, prerequisite: [top-bar-nav-depth-3.md](https://github.com/LongMorse/LongMorse/blob/main/docs/plans/top-bar-nav-depth-3.md)). Level 1 combines Season and Year with the year as a suffix (`"Advent (A)"`, `"Christmas (A)"`, …, `"Ordinary Time (C)"`) so narrow-screen ellipsis clips the rarely changing year rather than the season. Contains Sundays, principal festivals, and daily readings, with a per-Work `settingsSchema` toggle to show/hide daily readings (`IsDaily`).
*   **One unit per reading:** Each occasion/day is a `group`, and each reading (First Reading, Psalm, Second Reading, Gospel) is a separate playable `unit` inside it in liturgical order; `LongMorse`'s auto-advance moves forward through the readings and stops at the occasion boundary.
*   **Alternate tracks (Ordinary Time):**
    *   **Semi-continuous** (Year A/B/C track walking through OT books week by week)
    *   **Complementary** (OT readings paired thematically with the Gospel)
    *   Controlled via a per-Work `settingsSchema` enum (filtering `PlanReading.Tracks`), keeping the same `entryId` across tracks and giving paired track-specific readings distinct `readingId`s (e.g., `first-sc` / `first-comp`, `psalm-sc` / `psalm-comp`) while shared readings (`second`, `gospel`) keep a single `readingId`.
*   **Partial verse ranges & discontiguous verses:** RCL specifies ranges such as `Matthew 5:1-12`, `Psalm 118:1-2, 14-24`, or optional bracketed verses (`[5:13-16]`). The `internal/usx/parser.go` slicer needs:
    *   `VerseFrom` / `VerseTo` filtering within a chapter, tracking `<verse eid="..."/>` and overlapping milestone ranges.
    *   Support for multiple `PassageRef` entries in the same chapter (for skipped middle verses like `1-2, 14-24`).
    *   Sub-verse letters (e.g., `1a`, `1b`) fall back to including the full containing verse and emitting a warning in `warnings[]`.
    *   Optional bracketed verses encoded with `PassageRef.Optional: true` and controlled by a per-Work boolean setting `includeOptionalVerses` (query param `bible.includeOptionalVerses`; `visibleForWork: { canonicalWorkId: "reading-plan/rcl" }`, `affectsOutline: false`, `scope: "thread"`, *"Include optional verses"*, default `true`; document in `/v1/help` that it applies per thread), affecting only `/v1/content` (server-side filtering; no outline refresh; HTTP `ETag`/cache key varies on `bible.includeOptionalVerses`; core re-fetches `/v1/content` while online to replace the cached document).
*   **Deuterocanonical / Apocryphal readings:** Certain occasions include optional/primary readings from books like `wis` (Wisdom), `sir` (Sirach), `bar` (Baruch), `tob` (Tobit), `jdt` (Judith), `1ma`/`2ma` (1–2 Maccabees), or `esg` (Greek Esther). Verified that `fetch.bible` contains no deuterocanonical books (even when an underlying translation includes them); for translations without those books, keep the unit in `/v1/outline` (annotated unavailable via `manifest.json`) and return a valid `LongMorseDocument` with `warnings[]` and a single `heading` block containing a `visual-only` annotation run with non-hideable `annotationType: "notice"` (never `annotationType: "heading"`, never `text` runs, and never `404`) so auto-advance through the occasion stays intact.
*   **Liturgical date computation (optional later):** Easter/Advent/Pentecost move each year. In the initial implementation, entries are keyed structurally with flat `entryId`s (`a-advent-1`, `a-easter-1`, `a-proper-04` for Sundays/festivals; `<year>-<anchor>-<dow>` such as `a-advent-1-thu` for daily weekday readings) so entry IDs do not change from year to year; optional client/server computus (Gregorian Easter calculation) for highlighting "today's reading" can be added later.

## Attribution Requirement

Any plugin UI or `GET /v1/help` entry exposing this reading plan must credit **Vanderbilt Divinity Library Revised Common Lectionary** and link to `https://lectionary.library.vanderbilt.edu/`.

**Permission basis:** *"The lectionary selections, scripture texts, and prayers may be freely used for non-profit purposes by worship leaders, teachers, and others in the Church and educational communities."* This plugin uses **only the lectionary selections** (references) for non-profit Church and educational use — no scripture texts or prayers are bundled from Vanderbilt.

## Authoritative Data Sources

Scope includes **all Sunday, principal festival, and daily readings** across Years A, B, and C:

*   **General user reference:** [https://lectionary.library.vanderbilt.edu/](https://lectionary.library.vanderbilt.edu/)
*   **Year A:** [https://lectionary.library.vanderbilt.edu/daily-readings?y=19920](https://lectionary.library.vanderbilt.edu/daily-readings?y=19920)
*   **Year B:** [https://lectionary.library.vanderbilt.edu/daily-readings?y=18921](https://lectionary.library.vanderbilt.edu/daily-readings?y=18921)
*   **Year C:** [https://lectionary.library.vanderbilt.edu/daily-readings?y=19342](https://lectionary.library.vanderbilt.edu/daily-readings?y=19342)

When implementing, extract all three years from those URLs into a single embedded JSON file (`internal/plans/rcl.json`) matching the unified `rcl` Work, and validate every `PassageRef` against lowercase 3-letter USX codes and chapter/verse bounds.

## Known Extraction Notes

*   **Omitted Vanderbilt pages (4 entries):** `Easter Vigil` (Years A, B, and C — `?z=s&d=41`) and `Annunciation of the Lord` (Year B — `?y=18921&z=h&d=30`) were omitted during automated extraction because those pages did not use the standard `<div id="pericope_*"><h2>` markup used by the other Sunday and festival pages.
*   **Upstream typo normalized (`c-advent-04-tue`):** Vanderbilt's Year C daily page lists `Romans:18-30` (missing the chapter number and colon placement). It is interpreted and included as `Romans 1:8-30`.

## Complexity & Scope

*   **`internal/usx/parser.go` verse-range slicing:** Medium — extend the streaming XML parser to slice by `(VerseFrom, VerseTo)` across paragraph boundaries with `<verse eid>` tracking, milestone range overlap, buffered headings, Psalm superscriptions (`d`), and full-verse fallback for sub-verse letters (`1a`/`1b`).
*   **RCL schedule data & tests (`internal/plans/rcl.json`):** Extraction of three yearly schedules from the Vanderbilt URLs above; automated tests check valid USX codes/bounds, `len(Ranges) > 0`, single-book invariant per `PlanReading`, no empty entries, no duplicate `entryId`s, paired `semi-continuous`/`complementary` tracks, and explicit `readingId` stability across tracks.
*   **Liturgical calendar / "This Sunday" helper (optional follow-up):** Separate follow-up using Gregorian Easter computus to map calendar dates to entry IDs.
