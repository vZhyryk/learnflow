//go:build integration

package worker

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	admindomain "learnflow_backend/internal/admin/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/redis/go-redis/v9"

	. "github.com/smartystreets/goconvey/convey"
)

type fanOutRunFixture struct {
	w            *AnnouncementFanOutWorker
	client       *redis.Client
	eventType    string
	key          string
	message      string
	inserts      atomic.Int32
	dlqWrites    atomic.Int32
	failInserts  atomic.Bool
	stopAndDrain func()
}

func newFanOutRunFixture(t *testing.T) *fanOutRunFixture {
	t.Helper()

	f := &fanOutRunFixture{client: redis.NewClient(&redis.Options{Addr: "localhost:6379"})}
	testutil.CleanupClose(t, f.client)

	announcementID := fmt.Sprintf("ann-run-%d", time.Now().UnixNano())
	f.eventType = uniqueEventType("fanout-run")
	f.message = fmt.Sprintf(`{"announcement_id":%q}`, announcementID)

	runner := &testutil.MockQueryRunner{
		QueryFn: func(context.Context, string, ...any) (pgx.Rows, error) {
			return &testutil.MockRows{Rows: []*testutil.MockRow{{ScanFn: func(dest ...any) error {
				*testutil.CastStr(dest[0], 0) = "user-1"
				return nil
			}}}}, nil
		},
		ExecFn: func(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
			if strings.Contains(sql, "failed_jobs") {
				f.dlqWrites.Add(1)
				return pgconn.CommandTag{}, nil
			}
			f.inserts.Add(1)
			if f.failInserts.Load() {
				return pgconn.CommandTag{}, testutil.ErrDBUnexpected
			}
			return pgconn.CommandTag{}, nil
		},
	}
	announcementRepo := &testutil.MockAnnouncementRepo{
		GetAnnouncementByIDFn: func(_ context.Context, id string) (*admindomain.Announcement, error) {
			return &admindomain.Announcement{ID: id, Channels: []admindomain.Channel{admindomain.EmailChannel}}, nil
		},
	}
	f.w = newTestAnnouncementFanOutWorker(runner, f.client, announcementRepo, defaultTestEntityConfigs())
	f.w.eventType = f.eventType
	f.key = generateIdempotencyKey(events.AnnouncementPayload{AnnouncementID: announcementID})

	t.Cleanup(func() {
		if err := f.client.Del(context.Background(), f.key, f.eventType).Err(); err != nil {
			t.Logf("cleanup del: %v", err)
		}
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		f.w.Run(ctx)
		close(done)
	}()
	f.stopAndDrain = func() {
		cancel()
		<-done
	}
	t.Cleanup(f.stopAndDrain)

	return f
}

func waitForCondition(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestAnnouncementFanOutWorkerRun_Integration(t *testing.T) {
	Convey("Given a running fan-out worker on real Redis", t, func() {
		f := newFanOutRunFixture(t)
		ctx := context.Background()

		Convey("When an announcement is queued, it is fanned out once and the key is kept for the done TTL", func() {
			So(f.client.LPush(ctx, f.eventType, f.message).Err(), ShouldBeNil)

			waitForCondition(t, 10*time.Second, "the idempotency key to be finalized", func() bool {
				return f.client.Get(ctx, f.key).Val() == "done"
			})

			So(f.inserts.Load(), ShouldEqual, 1)
			So(f.client.TTL(ctx, f.key).Val(), ShouldBeGreaterThan, fanOutLeaseTTL)
		})

		Convey("When the same announcement is queued twice, the second message is skipped", func() {
			So(f.client.LPush(ctx, f.eventType, f.message, f.message).Err(), ShouldBeNil)

			waitForCondition(t, 10*time.Second, "the queue to drain", func() bool {
				return f.client.LLen(ctx, f.eventType).Val() == 0 && f.client.Get(ctx, f.key).Val() == "done"
			})

			So(f.inserts.Load(), ShouldEqual, 1)
		})

		Convey("When the message is not valid JSON, the worker keeps running and handles the next one", func() {
			So(f.client.LPush(ctx, f.eventType, "not-json", f.message).Err(), ShouldBeNil)

			waitForCondition(t, 10*time.Second, "the valid message to be fanned out", func() bool {
				return f.client.Get(ctx, f.key).Val() == "done"
			})

			So(f.inserts.Load(), ShouldEqual, 1)
		})
	})
}

// Every retry backs off (about 2 s, 4 s, 8 s), so this scenario takes ~15 s.
func TestAnnouncementFanOutWorkerRunFailure_Integration(t *testing.T) {
	Convey("Given a running fan-out worker whose inserts always fail", t, func() {
		f := newFanOutRunFixture(t)
		f.failInserts.Store(true)

		Convey("When retries are exhausted, the event goes to the DLQ and the idempotency key is released", func() {
			So(f.client.LPush(context.Background(), f.eventType, f.message).Err(), ShouldBeNil)

			waitForCondition(t, 60*time.Second, "the DLQ write", func() bool { return f.dlqWrites.Load() >= 1 })

			So(f.inserts.Load(), ShouldEqual, attemptsCount)
			waitForCondition(t, 5*time.Second, "the key to be released", func() bool {
				return f.client.Exists(context.Background(), f.key).Val() == 0
			})
		})
	})
}
