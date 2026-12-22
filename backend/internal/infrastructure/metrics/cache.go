package metrics

import (
	"context"
	"sync"
	"time"
)

// collectTimeout bounds one refresh of a scrape-time snapshot, so a slow Redis or database cannot stall /metrics.
const collectTimeout = 2 * time.Second

// snapshotCache refreshes a value at most once per ttl; concurrent scrapes share one refresh.
type snapshotCache[T any] struct {
	mu    sync.Mutex
	ttl   time.Duration
	now   func() time.Time
	load  func(ctx context.Context) T
	at    time.Time
	value T
	fresh bool
}

func newSnapshotCache[T any](ttl time.Duration, load func(ctx context.Context) T) *snapshotCache[T] {
	return &snapshotCache[T]{ttl: ttl, now: time.Now, load: load}
}

func (c *snapshotCache[T]) get() T {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.fresh && c.now().Sub(c.at) < c.ttl {
		return c.value
	}

	ctx, cancel := context.WithTimeout(context.Background(), collectTimeout)
	defer cancel()

	c.value, c.at, c.fresh = c.load(ctx), c.now(), true

	return c.value
}
