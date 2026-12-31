# Self-Hosting & Deployment Documentation

Use [deploy/podman-compose.yml](../../deploy/podman-compose.yml) and [deploy/examples/plugins.json](../../deploy/examples/plugins.json) to test or deploy `LongMorse-Bible` alongside `longmorse-core`.

`longmorse-bible` fetches openly licensed scripture translations from `https://bible.helloao.org` (primary) and `https://v1.fetch.bible` (secondary), so it attaches `default` egress alongside `longmorse_internal` and mounts `./cache/bible:/cache:rw,U,Z` for persistent metadata and content caching.

## Standalone Local Compose Stack

1. **Build local images:**
   ```sh
   make container
   make -C ../LongMorse container
   ```
2. **Prepare an external runtime directory (outside the git checkout):**
   ```sh
   DEPLOY_DIR="../longmorse-bible-deploy"
   mkdir -p "$DEPLOY_DIR/data" "$DEPLOY_DIR/config" "$DEPLOY_DIR/cache/bible"
   cp deploy/podman-compose.yml "$DEPLOY_DIR/podman-compose.yml"
   cp deploy/examples/plugins.json "$DEPLOY_DIR/config/plugins.json"
   cd "$DEPLOY_DIR"
   ```
   *(For plain `http://127.0.0.1:8080` local testing without TLS, uncomment `LONGMORSE_INSECURE_DEV_COOKIES: "true"` in `$DEPLOY_DIR/podman-compose.yml`.)*
3. **Start and verify:**
   ```sh
   podman compose up -d
   podman exec longmorse-core longmorse admin plugin status --refresh
   ```

## Merging into an Existing LongMorse Stack

To add `longmorse-bible` alongside other plugins (such as `longmorse-text` or `longmorse-epub`):
1. Copy the `longmorse-bible` service block from [deploy/podman-compose.yml](../../deploy/podman-compose.yml) into your Compose file (`networks: [default, longmorse_internal]`).
2. Append `,http://longmorse-bible:8084` to `LONGMORSE_PLUGIN_URL_ALLOWLIST` on `longmorse-core`.
3. Add the `"bible"` object from [deploy/examples/plugins.json](../../deploy/examples/plugins.json) to your `config/plugins.json` and run `podman compose up -d`.

## Environment & CLI Configuration

All runtime settings can be supplied via environment variables or CLI flags (flags override environment variables).

| Environment Variable | CLI Flag | Default | Description |
| :--- | :--- | :--- | :--- |
| `LONGMORSE_BIBLE_LISTEN_ADDR` | `-listen` | `:8084` | HTTP listen address (`host:port`) |
| `LONGMORSE_BIBLE_CACHE_DIR` | `-cache-dir` | `/tmp/longmorse-bible-cache` *(container: `/cache`)* | Directory for cached metadata (`metadata/`) and content (`content/`) files |
| `LONGMORSE_BIBLE_CACHE_MAX_MB` | — | `256` | Content-tier LRU disk cache size cap in megabytes (positive integer; max `10000` entries). Metadata tier is fixed at `32 MB` / `2000` entries. |
| `LONGMORSE_BIBLE_HELLOAO_URL` | — | `https://bible.helloao.org` | Primary `bible.helloao.org` base URL (trailing `/` trimmed; explicit empty string disables) |
| `LONGMORSE_BIBLE_FETCHBIBLE_URL` | — | `https://v1.fetch.bible` | Secondary `fetch.bible` base URL (trailing `/` trimmed; explicit empty string disables) |

## Caching, Filtering & Ordering Behavior

- **Metadata caching (`metadata/`):** Persists `bible.helloao.org` `/api/available_translations.json` and `/api/{id}/books.json` plus `fetch.bible` `/bibles/manifest.json` (`32 MB`, up to `2000` entries) using `ETag`/`If-None-Match` (`304 Not Modified`) with a `24h` freshness TTL and stale-on-error fallback.
- **Content caching (`content/`):** Stores `helloao` per-chapter JSON and `fetch.bible` per-book USX 3.0 XML in a separate disk LRU cache (`LONGMORSE_BIBLE_CACHE_MAX_MB`, up to `10000` entries) with atomic temp+rename writes, payload validation before caching, and singleflight deduplication.
- **Negative cache & circuit breaker:** HTTP `404` responses are cached in memory for `5m` (bounded at `2048` entries, pruning expired entries on insert). Transient failures (`5xx`, `429`, timeouts, network errors) trip a per-source cooldown circuit breaker so cache misses fall back to the secondary source without per-request failure latency.
- **License allowlist:** Allows `public`, `cc-by`, `cc-by-sa`, `cc-by-nc`, `cc-by-nc-sa`, `cc-by-nd`, `cc-by-nc-nd`, and equivalent structured licenses whose restrictions are limited to attribution, non-commercial use, no derivatives, or share-alike (including GNU FDL 1.3). Missing or unrecognized license fields fail closed.
- **Promoted & non-obsolete translations:** Default browse lists exclude translations marked `niche`/`archaic` or published before `1997` (keeping translations with unknown year unless tagged `niche`/`archaic`), placing excluded entries under the per-language *Older & niche translations* group, and promote translations configured in [internal/config/promoted.json](../../internal/config/promoted.json).
- **Canon ordering:** Users can select `protestant`, `catholic`, `orthodox-eastern`, `orthodox-slavonic`, or `orthodox-ethiopian` via the `?bible.canon=` source setting. Any valid 3-letter book codes absent from the chosen canon appear in *Additional Books*.

## Health & Troubleshooting

- **Health check:** `GET /v1/healthz` returns `200 OK` without blocking on upstream.
- **TLS certificates:** The `FROM scratch` container image bundles `/etc/ssl/certs/ca-certificates.crt` for HTTPS requests to `bible.helloao.org` and `v1.fetch.bible`.
- **Rootless Podman permissions:** Use `:rw,U,Z` on the `./cache/bible:/cache` bind mount so UID/GID `65532:65532` can write cached files. On rootful Docker, use `./cache/bible:/cache:rw` and `chown -R 65532:65532 ./cache/bible`.
