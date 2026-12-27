package cache_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LongMorse/LongMorse-Bible/internal/cache"
)

func TestDiskLRUAndEviction(t *testing.T) {
	c, err := cache.NewDiskLRU(t.TempDir(), 100, 2)
	if err != nil {
		t.Fatalf("NewDiskLRU: %v", err)
	}
	if err := c.Put("k1", []byte("one")); err != nil {
		t.Fatalf("Put k1: %v", err)
	}
	time.Sleep(2 * time.Millisecond)
	if err := c.Put("k2", []byte("two")); err != nil {
		t.Fatalf("Put k2: %v", err)
	}
	// Access k1 so k2 becomes oldest.
	if got, ok := c.Get("k1"); !ok || string(got) != "one" {
		t.Fatalf("Get k1 = (%q, %v)", got, ok)
	}
	time.Sleep(2 * time.Millisecond)
	if err := c.Put("k3", []byte("three")); err != nil {
		t.Fatalf("Put k3: %v", err)
	}
	if _, ok := c.Get("k2"); ok {
		t.Fatal("expected oldest entry k2 evicted")
	}
	if _, ok := c.Get("k1"); !ok {
		t.Fatal("expected recently read k1 retained")
	}
	c.Delete("k1")
	if _, ok := c.Get("k1"); ok {
		t.Fatal("expected deleted k1 absent")
	}
}

func TestSingleflightDeduplication(t *testing.T) {
	var g cache.Group
	var runs atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			val, err := g.Do("same", func() ([]byte, error) {
				runs.Add(1)
				time.Sleep(20 * time.Millisecond)
				return []byte("ok"), nil
			})
			if err != nil || string(val) != "ok" {
				t.Errorf("Do = (%q, %v)", val, err)
			}
		}()
	}
	wg.Wait()
	if runs.Load() != 1 {
		t.Fatalf("expected 1 upstream call, got %d", runs.Load())
	}
}
