package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os/signal"
	"path/filepath"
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
	flag.Parse()

	if err := cfg.Validate(); err != nil {
		log.Fatalf("invalid configuration: %v", err)
	}
	promoted, err := config.LoadPromoted()
	if err != nil {
		log.Fatalf("load promoted translations: %v", err)
	}
	contentCache, err := cache.NewDiskLRU(filepath.Join(*cacheDir, "content"), cfg.CacheMaxBytes, cfg.CacheMaxEntries)
	if err != nil {
		log.Fatalf("init content disk cache: %v", err)
	}
	metaCache, err := cache.NewDiskLRU(filepath.Join(*cacheDir, "metadata"), cfg.MetadataCacheMaxBytes, cfg.MetadataCacheMaxEntries)
	if err != nil {
		log.Fatalf("init metadata disk cache: %v", err)
	}
	var sources []upstream.Source
	if cfg.HelloAOBaseURL != "" {
		sources = append(sources, upstream.NewHelloAOClient(cfg.HelloAOBaseURL, contentCache, metaCache))
	}
	if cfg.FetchBibleBaseURL != "" {
		fb := upstream.NewClient(cfg.FetchBibleBaseURL, contentCache)
		fb.SetMetaCache(metaCache)
		sources = append(sources, fb)
	}
	reg := upstream.NewRegistry(sources...)
	handler := server.New(reg, promoted)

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
