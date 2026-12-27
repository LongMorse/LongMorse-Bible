# Development Notes

`LongMorse-Bible` is a pure Go standard-library plugin (zero external dependencies in `go.mod`).

## Common Commands

```sh
make build      # Static CGO_ENABLED=0 binary (./longmorse-bible)
make test       # go test -race -count=1 -cover ./...
make lint       # go vet ./... && golangci-lint run ./...
make hygiene    # Repo hygiene checks
make container  # Build local Containerfile image
make clean      # Remove built binary
```

## Running Locally

```sh
./longmorse-bible -listen 127.0.0.1:8084 -cache-dir /tmp/longmorse-bible-cache
```

See [docs/self-hosting/README.md](../self-hosting/README.md) for all environment variables and CLI flags.

## Contract Conformance (`longmorse-tck`)

With the server running locally, run the TCK from the sibling `LongMorse` repository:

```sh
cd ../LongMorse && go run ./cmd/longmorse-tck -url http://127.0.0.1:8084
```

## Design & Architecture Notes

- See [docs/designs/longmorse-bible.md](../designs/longmorse-bible.md) for the endpoint contract, `fetch.bible` quirks, caching rules, canonical book ordering tables, and USX 3.0 parser behavior.
- Promoted translation ordering lives as data in [internal/config/promoted.json](../../internal/config/promoted.json).
- Localized book names (`bookNames`) and standard chapter counts (`standardChapters`) live in [internal/canon/canon.go](../../internal/canon/canon.go).
- Localized UI labels (`uiMessages`) live in [internal/server/server.go](../../internal/server/server.go).
