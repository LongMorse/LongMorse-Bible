package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/LongMorse/LongMorse-Bible/internal/cache"
	"github.com/LongMorse/LongMorse-Bible/internal/config"
	"github.com/LongMorse/LongMorse-Bible/internal/server"
	"github.com/LongMorse/LongMorse-Bible/internal/upstream"
)

func main() {
	cfg := config.DefaultConfig()
	listenAddr := flag.String("listen", cfg.ListenAddr, "HTTP listen address")
	cacheDir := flag.String("cache-dir", cfg.CacheDir, "Disk cache directory")
	upstreamURL := flag.String("upstream", cfg.UpstreamBaseURL, "Upstream fetch.bible base URL")
	flag.Parse()

	promoted, err := config.LoadPromoted()
	if err != nil {
		log.Fatalf("load promoted translations: %v", err)
	}
	bookCache, err := cache.NewDiskLRU(*cacheDir, cfg.CacheMaxBytes, cfg.CacheMaxEntries)
	if err != nil {
		log.Fatalf("init disk cache: %v", err)
	}
	up := upstream.NewClient(*upstreamURL, bookCache)
	handler := server.New(up, promoted)

	srv := &http.Server{
		Addr:              *listenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx) //nolint:errcheck // best-effort graceful shutdown
	}()

	log.Printf("longmorse-bible listening on %s", *listenAddr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("listen error: %v", err)
	}
}
