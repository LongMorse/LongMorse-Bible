// Package cache implements a bounded LRU disk cache with atomic temp+rename
// writes and a stdlib singleflight group for deduplicating upstream fetches.
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DiskLRU caches arbitrary byte payloads on disk bounded by total bytes and entry count.
type DiskLRU struct {
	dir        string
	maxBytes   int64
	maxEntries int
	mu         sync.Mutex
	entries    map[string]*lruEntry
	totalBytes int64
}

type lruEntry struct {
	path     string
	size     int64
	lastUsed time.Time
}

// NewDiskLRU initializes a bounded LRU disk cache rooted at dir.
func NewDiskLRU(dir string, maxBytes int64, maxEntries int) (*DiskLRU, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create cache dir: %w", err)
	}
	if maxBytes <= 0 {
		maxBytes = 256 * 1024 * 1024
	}
	if maxEntries <= 0 {
		maxEntries = 500
	}
	return &DiskLRU{
		dir:        dir,
		maxBytes:   maxBytes,
		maxEntries: maxEntries,
		entries:    make(map[string]*lruEntry),
	}, nil
}

func (c *DiskLRU) keyPath(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:])+".bin")
}

// Get reads a cached payload if present and updates its LRU timestamp.
func (c *DiskLRU) Get(key string) ([]byte, bool) {
	p := c.keyPath(key)
	c.mu.Lock()
	e, ok := c.entries[key]
	if ok {
		e.lastUsed = time.Now()
	}
	c.mu.Unlock()

	data, err := os.ReadFile(p) //nolint:gosec // hashed path inside cache dir
	if err != nil {
		if ok {
			c.Delete(key)
		}
		return nil, false
	}
	if !ok {
		c.mu.Lock()
		c.entries[key] = &lruEntry{path: p, size: int64(len(data)), lastUsed: time.Now()}
		c.totalBytes += int64(len(data))
		c.evictLocked()
		c.mu.Unlock()
	}
	return data, true
}

// Put writes data atomically via temp file + rename and evicts oldest entries if over budget.
func (c *DiskLRU) Put(key string, data []byte) error {
	p := c.keyPath(key)
	tmp, err := os.CreateTemp(c.dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp cache file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath) //nolint:errcheck // best-effort cleanup
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close() //nolint:errcheck // closing after write error
		return fmt.Errorf("write temp cache file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp cache file: %w", err)
	}
	if err := os.Rename(tmpPath, p); err != nil {
		return fmt.Errorf("rename temp cache file: %w", err)
	}
	cleanup = false

	c.mu.Lock()
	if prev, ok := c.entries[key]; ok {
		c.totalBytes -= prev.size
	}
	c.entries[key] = &lruEntry{path: p, size: int64(len(data)), lastUsed: time.Now()}
	c.totalBytes += int64(len(data))
	c.evictLocked()
	c.mu.Unlock()
	return nil
}

// Delete removes key from memory tracking and disk (used on corrupt XML eviction).
func (c *DiskLRU) Delete(key string) {
	p := c.keyPath(key)
	c.mu.Lock()
	if prev, ok := c.entries[key]; ok {
		c.totalBytes -= prev.size
		delete(c.entries, key)
	}
	c.mu.Unlock()
	_ = os.Remove(p) //nolint:errcheck // best-effort removal
}

func (c *DiskLRU) evictLocked() {
	for len(c.entries) > c.maxEntries || c.totalBytes > c.maxBytes {
		var oldestKey string
		var oldestTime time.Time
		for k, e := range c.entries {
			if oldestKey == "" || e.lastUsed.Before(oldestTime) {
				oldestKey = k
				oldestTime = e.lastUsed
			}
		}
		if oldestKey == "" {
			return
		}
		e := c.entries[oldestKey]
		c.totalBytes -= e.size
		delete(c.entries, oldestKey)
		_ = os.Remove(e.path) //nolint:errcheck // best-effort eviction
	}
}

// Group deduplicates concurrent calls sharing the same string key.
type Group struct {
	mu    sync.Mutex
	calls map[string]*flightCall
}

type flightCall struct {
	wg  sync.WaitGroup
	val []byte
	err error
}

// Do executes fn once per concurrent key; all waiting callers share the result.
func (g *Group) Do(key string, fn func() ([]byte, error)) ([]byte, error) {
	g.mu.Lock()
	if g.calls == nil {
		g.calls = make(map[string]*flightCall)
	}
	if c, ok := g.calls[key]; ok {
		g.mu.Unlock()
		c.wg.Wait()
		return c.val, c.err
	}
	c := &flightCall{}
	c.wg.Add(1)
	g.calls[key] = c
	g.mu.Unlock()

	c.val, c.err = fn()
	c.wg.Done()

	g.mu.Lock()
	delete(g.calls, key)
	g.mu.Unlock()
	return c.val, c.err
}
