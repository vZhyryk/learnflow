package worker

import (
	"context"
	"fmt"
	"learnflow_backend/internal/shared/testutil"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

// TestNewAnnouncementCleanUpWorker only checks wiring; poll's branches are covered once, on the shared
// CleanupWorker[T] engine, by the outbox and Run tests.
func TestNewAnnouncementCleanUpWorker(t *testing.T) {
	Convey("Given a NewAnnouncementCleanUpWorker", t, func() {
		Convey("When wiring the cleanup worker", func() {
			w := NewAnnouncementCleanUpWorker(&testutil.MockQueryRunner{}, testutil.NewTestLogger(), 24*time.Hour)

			So(w.cleanUpQuery, ShouldEqual, queryDeleteAnnouncementDeliveries)
			So(w.workerName, ShouldEqual, "AnnouncementCleanupWorker")
			So(w.pollInterval, ShouldEqual, 24*time.Hour)
		})
	})
}

func TestTokenCleanupWorkers(t *testing.T) {
	Convey("NewTokenCleanupWorkers", t, func() {
		var gotQueries []string
		runner := &testutil.MockQueryRunner{
			ExecFn: func(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
				gotQueries = append(gotQueries, sql)
				return pgconn.NewCommandTag("DELETE 0"), nil
			},
		}

		workers := NewTokenCleanupWorkers(runner, testutil.NewTestLogger(), time.Hour)

		Convey("it returns one worker per token table, each deleting only expired rows", func() {
			So(workers, ShouldHaveLength, len(tokenTables))

			for _, w := range workers {
				cw, ok := w.(*CleanupWorker[TokenCleanupWorker])
				So(ok, ShouldBeTrue)
				cw.poll(context.Background())
			}

			So(gotQueries, ShouldHaveLength, len(tokenTables))
			for i, table := range tokenTables {
				So(gotQueries[i], ShouldContainSubstring, "DELETE FROM "+table)
				So(gotQueries[i], ShouldContainSubstring, "expires_at < now()")
				So(gotQueries[i], ShouldContainSubstring, "LIMIT 1000")
			}
		})
	})
}

func TestSessionCleanupWorker(t *testing.T) {
	Convey("NewSessionCleanupWorker", t, func() {
		var gotQuery string
		runner := &testutil.MockQueryRunner{
			ExecFn: func(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
				gotQuery = sql
				return pgconn.NewCommandTag("DELETE 0"), nil
			},
		}

		NewSessionCleanupWorker(runner, testutil.NewTestLogger(), time.Hour).poll(context.Background())

		So(gotQuery, ShouldContainSubstring, "DELETE FROM user_sessions")
		So(gotQuery, ShouldContainSubstring, "interval '"+sessionRetention+"'")
	})
}

func newTestOutboxCleanupWorker(runner *testutil.MockQueryRunner) *CleanupWorker[OutboxCleanupWorker] {
	return NewOutboxCleanupWorker(runner, testutil.NewTestLogger(), 24*time.Hour)
}

func TestOutboxCleanupWorkerPollExecFails(t *testing.T) {
	Convey("Given an OutboxCleanupWorker", t, func() {
		Convey("When Exec fails", func() {
			calls := 0
			runner := &testutil.MockQueryRunner{
				ExecFn: func(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
					calls++
					return pgconn.CommandTag{}, testutil.ErrDBUnexpected
				},
			}
			w := newTestOutboxCleanupWorker(runner)

			// The Exec error is only logged; what is observable is that poll stops after the first failed batch.
			w.poll(context.Background())

			So(calls, ShouldEqual, 1)
		})
	})
}

func TestOutboxCleanupWorkerPollPartialBatch(t *testing.T) {
	Convey("Given an OutboxCleanupWorker", t, func() {
		Convey("When a single batch deletes fewer rows than the batch size", func() {
			var gotQuery string
			calls := 0
			runner := &testutil.MockQueryRunner{
				ExecFn: func(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
					calls++
					gotQuery = sql
					return pgconn.NewCommandTag("DELETE 3"), nil
				},
			}
			w := newTestOutboxCleanupWorker(runner)

			w.poll(context.Background())

			So(calls, ShouldEqual, 1)
			So(gotQuery, ShouldEqual, queryDeletePublishedOutbox)
		})
	})
}

func fullThenPartialBatchExecFn(calls *int) func(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return func(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
		*calls++
		if *calls < 3 {
			return pgconn.NewCommandTag(fmt.Sprintf("DELETE %d", cleanupBatchSize)), nil
		}
		return pgconn.NewCommandTag("DELETE 0"), nil
	}
}

func TestOutboxCleanupWorkerPollLoopsUntilPartialBatch(t *testing.T) {
	Convey("Given an OutboxCleanupWorker", t, func() {
		Convey("When a full batch is deleted, poll loops until a partial batch is returned", func() {
			calls := 0
			runner := &testutil.MockQueryRunner{ExecFn: fullThenPartialBatchExecFn(&calls)}
			w := newTestOutboxCleanupWorker(runner)

			w.poll(context.Background())

			So(calls, ShouldEqual, 3)
		})
	})
}

func TestOutboxCleanupWorkerPollCtxAlreadyCancelled(t *testing.T) {
	Convey("Given an OutboxCleanupWorker", t, func() {
		Convey("When ctx is already cancelled", func() {
			calls := 0
			runner := &testutil.MockQueryRunner{
				ExecFn: func(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
					calls++
					return pgconn.NewCommandTag("DELETE 0"), nil
				},
			}
			w := newTestOutboxCleanupWorker(runner)

			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			w.poll(ctx)

			So(calls, ShouldEqual, 0)
		})
	})
}

func TestCleanupWorkerRun(t *testing.T) {
	Convey("Given a cleanup worker with a short poll interval", t, func() {
		polled := make(chan struct{}, 8)
		runner := &testutil.MockQueryRunner{
			ExecFn: func(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
				select {
				case polled <- struct{}{}:
				default:
				}
				return pgconn.NewCommandTag("DELETE 0"), nil
			},
		}
		w := NewOutboxCleanupWorker(runner, testutil.NewTestLogger(), 10*time.Millisecond)
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		done := make(chan struct{})
		go func() {
			w.Run(ctx)
			close(done)
		}()

		Convey("When it runs, it polls repeatedly and returns once the context is cancelled", func() {
			awaitSignal(t, polled, "the first poll")
			awaitSignal(t, polled, "the second poll")

			cancel()

			awaitSignal(t, done, "Run to return after cancellation")
		})
	})
}

func awaitSignal[T any](t *testing.T, ch <-chan T, what string) {
	t.Helper()

	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestCleanupWorkerRunPollsAtStart(t *testing.T) {
	Convey("Given a cleanup worker whose poll interval is far longer than the test", t, func() {
		polled := make(chan struct{}, 1)
		runner := &testutil.MockQueryRunner{
			ExecFn: func(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
				select {
				case polled <- struct{}{}:
				default:
				}
				return pgconn.NewCommandTag("DELETE 0"), nil
			},
		}
		w := NewOutboxCleanupWorker(runner, testutil.NewTestLogger(), time.Hour)
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		go w.Run(ctx)

		Convey("When it starts, it cleans up at once instead of waiting a full interval", func() {
			awaitSignal(t, polled, "the poll at start")
		})
	})
}

func TestNewNotificationCleanupWorker(t *testing.T) {
	Convey("Given a NewNotificationCleanupWorker", t, func() {
		w := NewNotificationCleanupWorker(&testutil.MockQueryRunner{}, testutil.NewTestLogger(), 24*time.Hour)

		Convey("It deletes only email records and carries its own name", func() {
			So(w.cleanUpQuery, ShouldEqual, queryDeleteEmailNotifications)
			So(w.cleanUpQuery, ShouldContainSubstring, "channel = 'email'")
			So(w.workerName, ShouldEqual, "NotificationCleanupWorker")
		})
	})
}
