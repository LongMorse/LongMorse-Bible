# Plan: Control Section Heading Playability

*   **Status:** Ready for implementation
*   **Date:** 2026-12-28
*   **Related Design:** [LongMorse-Bible Design Document](../designs/longmorse-bible.md)
*   **Related Plan:** [Non-Sequential Reading Plans](./reading-plans.md)

--------------------------------------------------------------------------------

## Problem

In `LongMorse-Bible`, section headings (`s`, `s1`–`s3`) are currently emitted with `Playability: "keyed"` (`internal/usx/parser.go:346`). The existing `showSectionHeadings` setting (`internal/server/server.go:128-133`) uses `presentation: { annotationType: "heading", whenFalse: "hide" }`, so users can only show-and-key headings or hide them completely — there is no way to display section headings visually without keying them in Morse.

## Goal

Allow users to display section headings visually only (`Playability: "visual-only"`) by default, optionally keyed in Morse, implemented as a separate commit in `LongMorse-Bible` before reading plans so the behavior change for sequential Bible reading is isolated.

## Recommended Design (Option 1 — `LongMorse-Bible` Only, Zero Core Changes)

1.  Emit section headings (`s`, `s1`–`s3`) with `Playability: "visual-only"` by default in `internal/usx/parser.go`, keeping `showSectionHeadings` (`whenFalse: "hide"`) for visual visibility.
2.  Add a non-presentation boolean setting `keySectionHeadings` (`scope: "global"`, `default: false`, `visibleWhen: { setting: "showSectionHeadings", equals: true }`) in `internal/server/server.go` so it hides when section headings are turned off.
    *   In `handleContent`, parse `<pluginId>.keySectionHeadings` strictly (`"true"` → `"keyed"`, omitted/anything else → `"visual-only"`).
    *   No ETag hazard: `handleContent` writes via `writeJSONWithCT` (`internal/server/server.go:493`), which emits no `ETag` header.
3.  Update `GET /v1/help` copy to document `keySectionHeadings` and note that toggling it updates the active chapter immediately when online (due to `LongMorse` `6e55230` re-fetching active `on-demand` units on non-presentation setting changes) and applies to other cached chapters on next fetch (while offline toggles keep the cached chapter).

### Why not two `presentation` rules on `"heading"`?

`LongMorse` core already supports `presentation.whenFalse: "mute"` (which maps `"keyed"` → `"visual-only"` offline in `web/src/core/timeline.ts:372-375`). However, `presentationStates` is keyed by `run.annotationType` (`Record<string, PresentationSettingState>`), so declaring two presentation settings targeting `"heading"` (`showSectionHeadings` with `whenFalse: "hide"` and `keySectionHeadings` with `whenFalse: "mute"`) would overwrite each other. Option 1 keeps this change strictly inside `LongMorse-Bible`.

## Deferred Alternatives

*   **Simpler variant (no new setting):** Emit `Playability: "visual-only"` unconditionally and keep only `showSectionHeadings` (`whenFalse: "hide"`), adding `keySectionHeadings` later if requested.
*   **Client-side offline mute:** Change `LongMorse` core's `presentationStates` to support multiple presentation rules per `annotationType`, allowing both `showSectionHeadings` (`hide`) and `keySectionHeadings` (`mute`) to work offline without re-fetching.

## Complexity & Scope

*   **Files touched:** `internal/usx/parser.go`, `internal/usx/parser_test.go`, `internal/server/server.go`, and `internal/server/server_test.go` (plus `GET /v1/help` copy in `internal/server/server.go`).
*   **No `LongMorse` core changes required.**
*   **Rollout:** Separate commit in `LongMorse-Bible` ahead of reading-plans implementation.
