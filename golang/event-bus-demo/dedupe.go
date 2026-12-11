package eventbus

import (
	"context"
	"sync"
	"time"
)

// dedupeCache is a bounded TTL set of event IDs used by WithDedupe.
type dedupeCache struct {
	mu       sync.Mutex
	window   time.Duration
	capacity int
	seen     map[string]time.Time
	order    []string
	ops      int
}

func newDedupeCache(window time.Duration, capacity int) *dedupeCache {
	assert(window > 0, "newDedupeCache: window must be positive")
	assert(capacity > 0, "newDedupeCache: capacity must be positive")
	return &dedupeCache{
		window:   window,
		capacity: capacity,
		seen:     make(map[string]time.Time, min(capacity, 1024)),
	}
}

// Contains reports whether id was recorded within the dedupe window.
func (d *dedupeCache) Contains(id string) bool {
	if d == nil {
		return false
	}
	assert(id != "", "dedupeCache.Contains: empty event id")
	now := time.Now()
	d.mu.Lock()
	defer d.mu.Unlock()
	ts, ok := d.seen[id]
	if !ok {
		return false
	}
	if now.Sub(ts) > d.window {
		delete(d.seen, id)
		return false
	}
	return true
}

// Add records id as processed.
func (d *dedupeCache) Add(id string) {
	if d == nil {
		return
	}
	assert(id != "", "dedupeCache.Add: empty event id")
	now := time.Now()
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.seen[id]; ok {
		d.seen[id] = now
		return
	}
	d.seen[id] = now
	d.order = append(d.order, id)
	d.ops++
	if d.ops%1024 == 0 {
		d.sweepLocked(now)
	}
	assert(len(d.seen) <= d.capacity+1, "dedupeCache.Add: cache exceeded capacity before eviction")
	for len(d.seen) > d.capacity && len(d.order) > 0 {
		oldest := d.order[0]
		d.order = d.order[1:]
		if _, ok := d.seen[oldest]; ok {
			delete(d.seen, oldest)
		}
	}
	assert(len(d.seen) <= d.capacity, "dedupeCache.Add: cache still exceeds capacity")
}

func (d *dedupeCache) sweepLocked(now time.Time) {
	for id, ts := range d.seen {
		if now.Sub(ts) > d.window {
			delete(d.seen, id)
		}
	}
}

// waitGroup waits for wg while honoring ctx.
func waitGroup(ctx context.Context, wg *sync.WaitGroup) error {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
