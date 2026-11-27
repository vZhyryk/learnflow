//go:build integration

package worker

import (
	"context"
	"errors"
	"testing"

	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"

	. "github.com/smartystreets/goconvey/convey"
)

// insertFailedJob inserts a failed_jobs row with the given starting attempt_count
// and returns its id, so markAsRetriedFailedSQL's attempt_count + 1 boundary can
// be exercised against a real Postgres.
func insertFailedJob(t *testing.T, ctx context.Context, tx pgx.Tx, attemptCount int) (id string) {
	t.Helper()

	err := tx.QueryRow(ctx,
		`INSERT INTO failed_jobs (event_type, queue_name, payload_json, attempt_count, failed_at)
		 VALUES ($1, $2, $3, $4, now())
		 RETURNING id`,
		"user.registered", "email", `{"id":"u-1"}`, attemptCount,
	).Scan(&id)
	if err != nil {
		t.Fatalf("insertFailedJob: %v", err)
	}

	return id
}

func getFailedJobState(t *testing.T, ctx context.Context, tx pgx.Tx, id string) (attemptCount int, resolutionNote *string, resolved bool) {
	t.Helper()

	err := tx.QueryRow(ctx,
		`SELECT attempt_count, resolution_note, resolved_at IS NOT NULL FROM failed_jobs WHERE id = $1`,
		id,
	).Scan(&attemptCount, &resolutionNote, &resolved)
	if err != nil {
		t.Fatalf("getFailedJobState: %v", err)
	}

	return attemptCount, resolutionNote, resolved
}

func TestMarkAsRetriedFailedSQL_MaxRetriesBoundary_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a DLQRetryWorker backed by real Postgres", t, func() {
		Convey("When attempt_count + 1 is still below the ceiling, the row stays unresolved", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewDLQRetryWorker(tx, nil, testutil.NewTestLogger(), nil)
				id := insertFailedJob(t, ctx, tx, 4)

				w.markEntryFailed(ctx, errors.New("boom"), id, w.maxAttemptsCount)

				attemptCount, resolutionNote, resolved := getFailedJobState(t, ctx, tx, id)
				So(attemptCount, ShouldEqual, 5)
				So(resolutionNote, ShouldBeNil)
				So(resolved, ShouldBeFalse)
			})
		})

		Convey("When attempt_count + 1 reaches the ceiling, the row is resolved as max_retries_exceeded", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewDLQRetryWorker(tx, nil, testutil.NewTestLogger(), nil)
				id := insertFailedJob(t, ctx, tx, 5)

				w.markEntryFailed(ctx, errors.New("boom"), id, w.maxAttemptsCount)

				attemptCount, resolutionNote, resolved := getFailedJobState(t, ctx, tx, id)
				So(attemptCount, ShouldEqual, 6)
				So(resolutionNote, ShouldNotBeNil)
				So(*resolutionNote, ShouldEqual, "max_retries_exceeded")
				So(resolved, ShouldBeTrue)
			})
		})
	})
}

func hasRawToken(t *testing.T, ctx context.Context, tx pgx.Tx, id string) bool {
	t.Helper()

	var present bool
	err := tx.QueryRow(ctx, `SELECT payload_json ? 'raw_token' FROM failed_jobs WHERE id = $1`, id).Scan(&present)
	if err != nil {
		t.Fatalf("hasRawToken: %v", err)
	}

	return present
}

func TestFailedJobRawTokenScrubbed_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a failed_jobs row carrying a one-time token", t, func() {
		insertWithToken := func(ctx context.Context, tx pgx.Tx, attempts int) string {
			var id string
			err := tx.QueryRow(ctx,
				`INSERT INTO failed_jobs (event_type, queue_name, payload_json, attempt_count, failed_at)
				 VALUES ('user.registered', 'email', '{"user_id":"u-1","raw_token":"secret"}', $1, now())
				 RETURNING id`, attempts).Scan(&id)
			So(err, ShouldBeNil)
			return id
		}

		Convey("When a retry fails below the ceiling, the token is kept for the next retry", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewDLQRetryWorker(tx, nil, testutil.NewTestLogger(), nil)
				id := insertWithToken(ctx, tx, 0)

				w.markEntryFailed(ctx, errors.New("boom"), id, w.maxAttemptsCount)

				So(hasRawToken(t, ctx, tx, id), ShouldBeTrue)
			})
		})

		Convey("When the ceiling is reached, the token is removed", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewDLQRetryWorker(tx, nil, testutil.NewTestLogger(), nil)
				id := insertWithToken(ctx, tx, w.maxAttemptsCount-1)

				w.markEntryFailed(ctx, errors.New("boom"), id, w.maxAttemptsCount)

				So(hasRawToken(t, ctx, tx, id), ShouldBeFalse)
			})
		})

		Convey("When the retry succeeds, the token is removed", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewDLQRetryWorker(tx, nil, testutil.NewTestLogger(), nil)
				id := insertWithToken(ctx, tx, 0)

				w.markPublished(ctx, []string{id})

				So(hasRawToken(t, ctx, tx, id), ShouldBeFalse)
			})
		})
	})
}

// insertDLQRow inserts a failed_jobs row with a far-past failed_at so it sorts ahead of other packages' rows in the poll batch.
func insertDLQRow(ctx context.Context, t *testing.T, tx pgx.Tx, eventType string, attemptCount int, resolved bool) (id string) {
	t.Helper()

	err := tx.QueryRow(ctx,
		`INSERT INTO failed_jobs (event_type, queue_name, payload_json, attempt_count, failed_at, resolved_at)
		 VALUES ($1, 'email', '{"id":"u-1"}', $2, '2000-01-01', CASE WHEN $3 THEN now() END)
		 RETURNING id`,
		eventType, attemptCount, resolved,
	).Scan(&id)
	if err != nil {
		t.Fatalf("insertDLQRow: %v", err)
	}

	return id
}

func TestDLQRetryWorkerPoll_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given failed_jobs rows in several states and a working publisher", t, func() {
		Convey("Only unresolved rows below the ceiling are requeued and resolved; an unknown event type is closed at once", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				retryable := insertDLQRow(ctx, t, tx, "user.registered", 1, false)
				alreadyResolved := insertDLQRow(ctx, t, tx, "user.registered", 1, true)
				atCeiling := insertDLQRow(ctx, t, tx, "user.registered", dlqMaxAttempts, false)
				unknown := insertDLQRow(ctx, t, tx, "no.such.event", 0, false)

				published := map[string]int{}
				publisher := &mockPublisher{publish: func(_ context.Context, eventType events.EventType, _ any) error {
					published[string(eventType)]++
					return nil
				}}
				NewDLQRetryWorker(tx, publisher, testutil.NewTestLogger(), testutil.NoopTransactor{}).poll(ctx)

				note := func(id string) (resolutionNote *string, resolved bool, attempts int) {
					So(tx.QueryRow(ctx, `SELECT resolution_note, resolved_at IS NOT NULL, attempt_count FROM failed_jobs WHERE id = $1`, id).
						Scan(&resolutionNote, &resolved, &attempts), ShouldBeNil)
					return resolutionNote, resolved, attempts
				}

				So(published["user.registered"], ShouldBeGreaterThanOrEqualTo, 1)
				So(published["no.such.event"], ShouldEqual, 0)

				retried, retriedResolved, _ := note(retryable)
				So(retriedResolved, ShouldBeTrue)
				So(*retried, ShouldEqual, "retried_successfully")

				_, _, resolvedAttempts := note(alreadyResolved)
				So(resolvedAttempts, ShouldEqual, 1)

				ceilingNote, ceilingResolved, ceilingAttempts := note(atCeiling)
				So(ceilingNote, ShouldBeNil)
				So(ceilingResolved, ShouldBeFalse)
				So(ceilingAttempts, ShouldEqual, dlqMaxAttempts)

				unknownNote, unknownResolved, _ := note(unknown)
				So(unknownResolved, ShouldBeTrue)
				So(*unknownNote, ShouldEqual, "max_retries_exceeded")
			})
		})
	})
}
