# Plan: Non-Sequential Reading Plans

*   **Status:** Proposed — Future
*   **Date:** 2026-12-27
*   **Related Design:** [LongMorse-Bible Design Document (`fetch.bible` MVP)](../designs/longmorse-bible.md)

--------------------------------------------------------------------------------

## Overview

The `fetch.bible` MVP exposes sequential book/chapter outlines. This plan tracks future support for **non-sequential reading plans**, such as daily readings from the **Revised Common Lectionary** (RCL) or custom thematic schedules.

## Alignment With Initial Design

*   The internal document assembler in `docs/designs/longmorse-bible.md` already accepts an ordered slice `[]PassageRef` rather than assuming a single contiguous chapter.
*   Each reading-plan entry (e.g., a date or liturgical day) maps to a `WorkOutlineResponse` `unit` (or `group` of 3–4 readings) whose `pluginRef` resolves to an ordered list of passage ranges assembled into a single `LongMorseDocument` (preserving verse/section annotations and headings across passages).

## Open Design Items (To Expand Later)

*   Reading-plan data source format (static embedded schedule JSON/YAML vs. external feed).
*   Cross-chapter and partial-chapter verse ranges (e.g., `Psalm 23`, `Matthew 5:1-12`, alternating tracks).
*   Handling translations missing a scheduled book/verse range.
*   Local calendar / timezone selection for "today's reading" ordering.
