package metrics

import (
	"context"
	"sync"
	"time"
)

// collectTimeout bounds one refresh of a scrape-time snapshot, so a slow Redis or database cannot stall /metrics.
const collectTimeout = 2 * time.Second

// retryAfterFailure is how long an incomplete snapshot is reused before the next refresh attempt.
const retryAfterFailure = 5 * time.Second

// snapshotCache refreshes a value at most once per ttl (once per retryAfterFailure while it is incomplete);
// concurrent scrapes share one refresh.
type snapshotCache[T any] struct {
	mu       sync.Mutex
	ttl      time.Duration
	complete func(T) bool
	now      func() time.Time
	load     func(ctx context.Context) T
	at       time.Time
	value    T
}

func newSnapshotCache[T any](ttl time.Duration, load func(ctx context.Context) T, complete func(T) bool) *snapshotCache[T] {
	return &snapshotCache[T]{ttl: ttl, now: time.Now, load: load, complete: complete}
}

func (c *snapshotCache[T]) get() T {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.at.IsZero() && c.now().Sub(c.at) < c.currentTTL() {
		return c.value
	}

	ctx, cancel := context.WithTimeout(context.Background(), collectTimeout)
	defer cancel()

	c.value, c.at = c.load(ctx), c.now()

	return c.value
}

func (c *snapshotCache[T]) currentTTL() time.Duration {
	if c.complete != nil && !c.complete(c.value) {
		return min(c.ttl, retryAfterFailure)
	}

	return c.ttl
}
