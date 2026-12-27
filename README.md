# LongMorse-Bible

An external source plugin for [LongMorse](https://github.com/LongMorse/LongMorse) providing openly licensed Bible translations with structured navigation across Protestant, Catholic, and Orthodox canons.

## Status

**Implemented MVP (`fetch.bible`).** Pure Go standard-library plugin passing `longmorse-tck`, with `Makefile`, `Containerfile`, starter Podman Compose deployment, and GitHub Actions workflows (CI, container, release).

*   **Openly licensed translations via `fetch.bible`:** Allows `public`, `cc-by`, `cc-by-sa`, `cc-by-nc`, `cc-by-nc-sa`, `cc-by-nd`, and `cc-by-nc-nd`; excludes non-standard/custom licenses.
*   **Lazy per-book fetching & caching:** `/v1/outline` and `/v1/browse` make zero upstream book requests (using cached USX chapters when present, otherwise standard chapter counts). Books are fetched only when a chapter is opened and stored in a bounded disk LRU cache.
*   **USX canonical vocabulary:** Uses `canonicalWorkId: "bible-usx"` and 3-letter USX `canonicalUnitKey` values (`<book>/<chapter>`).
*   **Canonical book ordering:** Supports `protestant`, `catholic`, `orthodox-eastern`, `orthodox-slavonic`, and `orthodox-ethiopian` canons (`?bible.canon=`), grouping extra books under *Additional Books*.
*   **Promoted & non-obsolete lists:** Default browse views promote translations from [internal/config/promoted.json](./internal/config/promoted.json) and move older/niche translations (`year < 1997` or tagged `niche`/`archaic`) under a per-language *Older & niche translations* group.
*   **Design document:** [LongMorse-Bible Design Document](./docs/designs/longmorse-bible.md)
*   **Deferred plans (out of scope for MVP):**
    *   [Non-Sequential Reading Plans](./docs/plans/reading-plans.md) — future support for daily lectionaries (such as the Revised Common Lectionary).

## Getting Started

*   **Self-hosting & deployment:** See [docs/self-hosting/README.md](./docs/self-hosting/README.md) for standalone and merged Podman Compose setup (default listen address `:8084`), environment variables, and CLI flags.
*   **Build & verify locally:**
    ```sh
    make build
    make test
    make lint
    make hygiene
    ```

## Repository Layout

*   `cmd/longmorse-bible/` — server entrypoint
*   `internal/` — `cache`, `canon`, `config`, `server`, `upstream`, and `usx` packages
*   `deploy/` — starter `podman-compose.yml` and `examples/plugins.json`
*   `.github/workflows/` — CI, container, and release automation
*   `docs/designs/` — plugin design documents
*   `docs/plans/` — deferred and future feature plans
*   `docs/development/` — local development notes
*   `docs/self-hosting/` — deployment and operations guides
*   `docs/ephemeral/` — temporary working notes and review artifacts
