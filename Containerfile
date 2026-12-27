# Stage 1: Build static CGO_ENABLED=0 plugin binary
FROM docker.io/library/golang:1.27-alpine AS builder
WORKDIR /src

COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal

RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/longmorse-bible ./cmd/longmorse-bible

# Stage 2: Minimal scratch runtime running directly as non-root 65532:65532
FROM scratch

COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /out/longmorse-bible /usr/local/bin/longmorse-bible

ENV LONGMORSE_BIBLE_LISTEN_ADDR=":8084"
ENV LONGMORSE_BIBLE_CACHE_DIR="/cache"
USER 65532:65532
EXPOSE 8084

ENTRYPOINT ["/usr/local/bin/longmorse-bible"]
