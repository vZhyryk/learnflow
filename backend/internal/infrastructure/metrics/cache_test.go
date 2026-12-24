package metrics

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"
)

func TestSnapshotCache(t *testing.T) {
	Convey("Given a cache with a one-minute ttl", t, func() {
		var loads atomic.Int32
		now := time.Date(2031, 5, 1, 10, 0, 0, 0, time.UTC)
		cache := newSnapshotCache(time.Minute, func(_ context.Context) int { return int(loads.Add(1)) }, nil)
		cache.now = func() time.Time { return now }

		Convey("Concurrent scrapes share one load", func() {
			var wg sync.WaitGroup
			for range 20 {
				wg.Go(func() { cache.get() })
			}
			wg.Wait()

			So(loads.Load(), ShouldEqual, 1)
		})

		Convey("The value is reused within the ttl and reloaded after it", func() {
			first := cache.get()
			now = now.Add(30 * time.Second)
			within := cache.get()
			now = now.Add(31 * time.Second)
			after := cache.get()

			So(first, ShouldEqual, 1)
			So(within, ShouldEqual, 1)
			So(after, ShouldEqual, 2)
		})
	})
}

func TestSnapshotCacheRetriesAnIncompleteValue(t *testing.T) {
	Convey("Given a cache whose value is complete only from the second load", t, func() {
		var loads atomic.Int32
		now := time.Date(2031, 5, 1, 10, 0, 0, 0, time.UTC)
		cache := newSnapshotCache(time.Minute, func(_ context.Context) int { return int(loads.Add(1)) }, func(v int) bool { return v > 1 })
		cache.now = func() time.Time { return now }

		Convey("The incomplete value is retried after retryAfterFailure, the complete one only after the ttl", func() {
			first := cache.get()
			now = now.Add(retryAfterFailure + time.Second)
			second := cache.get()
			now = now.Add(retryAfterFailure + time.Second)
			third := cache.get()

			So(first, ShouldEqual, 1)
			So(second, ShouldEqual, 2)
			So(third, ShouldEqual, 2)
		})
	})
}
