package upstream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func fetchConcurrentManifests(t *testing.T, c *Client, n int) {
	t.Helper()
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m, err := c.GetManifest(context.Background())
			if err != nil {
				errs <- err
				return
			}
			if m == nil || len(m.Translations) != 1 {
				errs <- ErrUnavailable
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent GetManifest error: %v", err)
	}
}

func TestGetManifestConcurrentAnd304Safety(t *testing.T) {
	const manifestBody = `{
		"translations": {
			"eng_bsb": {
				"name": {"english": "Berean Standard Bible", "english_abbrev": "BSB"},
				"year": 2023,
				"copyright": {"licenses": [{"license": "public"}]},
				"books_ot": true,
				"books_nt": true
			},
			"eng_custom": {
				"name": {"english": "Custom License Bible", "english_abbrev": "CLB"},
				"year": 2022,
				"copyright": {"licenses": [{"license": {"forbid_commercial": true, "forbid_derivatives": true}}]},
				"books_ot": true,
				"books_nt": true
			}
		},
		"languages": {
			"eng": {"english": "English", "local": "English"}
		}
	}`

	var requests atomic.Int32
	var force304 atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if force304.Load() || r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte(manifestBody))
	}))
	defer srv.Close()

	// Unexpected 304 when nothing is cached must return an error, never (nil, nil).
	cEmpty := NewClient(srv.URL, nil)
	force304.Store(true)
	if m, err := cEmpty.GetManifest(context.Background()); err == nil || m != nil {
		t.Fatalf("expected error on 304 without cached manifest, got m=%v err=%v", m, err)
	}
	force304.Store(false)

	// Concurrent cold requests must all succeed with a non-nil manifest and coalesce into 1 fetch.
	c := NewClient(srv.URL, nil)
	now := time.Date(2026, 12, 27, 22, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	requests.Store(0)

	fetchConcurrentManifests(t, c, 8)
	if got := requests.Load(); got != 1 {
		t.Fatalf("expected 1 upstream request on cold concurrent burst, got %d", got)
	}

	// After TTL, 304 Not Modified must still return the cached non-nil manifest.
	now = now.Add(manifestTTL + time.Second)
	m, err := c.GetManifest(context.Background())
	if err != nil || m == nil || len(m.Translations) != 1 {
		t.Fatalf("304 refresh = m:%v err:%v", m, err)
	}
	if got := requests.Load(); got != 2 {
		t.Fatalf("expected 2 total upstream requests after TTL refresh, got %d", got)
	}
}
