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

// TestNewAnnouncementCleanUpWorker only checks wiring — poll's own branches (partial
// batch, full-batch loop, ctx cancellation, Exec failure) are exercised generically by
// TestOutboxCleanupWorkerPoll* in outbox_cleanup_test.go against the same CleanupWorker[T]
// engine, so they aren't duplicated here.
func TestNewAnnouncementCleanUpWorker(t *testing.T) {
	Convey("Given a NewAnnouncementCleanUpWorker", t, func() {
		Convey("When wiring the cleanup worker", func() {
			w := NewAnnouncementCleanUpWorker(&testutil.MockQueryRunner{}, testutil.NewTestLogger(), 24*time.Hour)

			So(w.cleanUpQuery, ShouldEqual, announcementCleanUpQuery)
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

			// Nothing to assert beyond "this does not panic" — the Exec error is only logged.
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
			So(gotQuery, ShouldEqual, deleteOutboxPublishedBatchSQL)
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
