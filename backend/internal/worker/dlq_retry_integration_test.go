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

func getFailedJobState(ctx context.Context, t *testing.T, tx pgx.Tx, id string) (attemptCount int, resolutionNote *string, resolved bool) {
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

const (
	tokenPayload = `{"user_id":"u-1","raw_token":"secret"}`
	// farPast sorts a row ahead of other packages' rows in the poll batch.
	farPast = "2000-01-01"
)

// failedJobRow describes a failed_jobs row to insert; zero values mean user.registered, an empty payload object, now and unresolved.
type failedJobRow struct {
	eventType string
	payload   string
	attempts  int
	failedAt  string
	resolved  bool
}

func insertFailedJob(ctx context.Context, t *testing.T, tx pgx.Tx, row failedJobRow) (id string) {
	t.Helper()

	if row.eventType == "" {
		row.eventType = "user.registered"
	}
	if row.payload == "" {
		row.payload = `{"id":"u-1"}`
	}
	if row.failedAt == "" {
		row.failedAt = "now"
	}

	err := tx.QueryRow(ctx,
		`INSERT INTO failed_jobs (event_type, queue_name, payload_json, attempt_count, failed_at, resolved_at)
		 VALUES ($1, 'email', $2, $3, $4::timestamptz, CASE WHEN $5 THEN now() END)
		 RETURNING id`,
		row.eventType, row.payload, row.attempts, row.failedAt, row.resolved,
	).Scan(&id)
	if err != nil {
		t.Fatalf("insertFailedJob: %v", err)
	}

	return id
}

func TestMarkAsRetriedFailedSQL_MaxRetriesBoundary_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a DLQRetryWorker backed by real Postgres", t, func() {
		Convey("When attempt_count + 1 is still below the ceiling, the row stays unresolved", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewDLQRetryWorker(tx, nil, testutil.NewTestLogger(), nil)
				id := insertFailedJob(ctx, t, tx, failedJobRow{attempts: 4})

				w.markEntryFailed(ctx, errors.New("boom"), id, w.maxAttemptsCount)

				attemptCount, resolutionNote, resolved := getFailedJobState(ctx, t, tx, id)
				So(attemptCount, ShouldEqual, 5)
				So(resolutionNote, ShouldBeNil)
				So(resolved, ShouldBeFalse)
			})
		})

		Convey("When attempt_count + 1 reaches the ceiling, the row is resolved as max_retries_exceeded", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewDLQRetryWorker(tx, nil, testutil.NewTestLogger(), nil)
				id := insertFailedJob(ctx, t, tx, failedJobRow{attempts: 5})

				w.markEntryFailed(ctx, errors.New("boom"), id, w.maxAttemptsCount)

				attemptCount, resolutionNote, resolved := getFailedJobState(ctx, t, tx, id)
				So(attemptCount, ShouldEqual, 6)
				So(resolutionNote, ShouldNotBeNil)
				So(*resolutionNote, ShouldEqual, "max_retries_exceeded")
				So(resolved, ShouldBeTrue)
			})
		})
	})
}

func hasRawToken(ctx context.Context, t *testing.T, tx pgx.Tx, id string) bool {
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
		Convey("When a retry fails below the ceiling, the token is kept for the next retry", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewDLQRetryWorker(tx, nil, testutil.NewTestLogger(), nil)
				id := insertFailedJob(ctx, t, tx, failedJobRow{payload: tokenPayload})

				w.markEntryFailed(ctx, errors.New("boom"), id, w.maxAttemptsCount)

				So(hasRawToken(ctx, t, tx, id), ShouldBeTrue)
			})
		})

		Convey("When the ceiling is reached, the token is removed", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewDLQRetryWorker(tx, nil, testutil.NewTestLogger(), nil)
				id := insertFailedJob(ctx, t, tx, failedJobRow{payload: tokenPayload, attempts: w.maxAttemptsCount - 1})

				w.markEntryFailed(ctx, errors.New("boom"), id, w.maxAttemptsCount)

				So(hasRawToken(ctx, t, tx, id), ShouldBeFalse)
			})
		})

		Convey("When the retry succeeds, the token is removed", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewDLQRetryWorker(tx, nil, testutil.NewTestLogger(), nil)
				id := insertFailedJob(ctx, t, tx, failedJobRow{payload: tokenPayload})

				w.markPublished(ctx, []string{id})

				So(hasRawToken(ctx, t, tx, id), ShouldBeFalse)
			})
		})
	})
}

func TestDLQRetryWorkerPoll_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given failed_jobs rows in several states and a working publisher", t, func() {
		Convey("Only unresolved rows below the ceiling are requeued and resolved; an unknown event type is closed at once", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				retryable := insertFailedJob(ctx, t, tx, failedJobRow{attempts: 1, failedAt: farPast})
				alreadyResolved := insertFailedJob(ctx, t, tx, failedJobRow{attempts: 1, failedAt: farPast, resolved: true})
				atCeiling := insertFailedJob(ctx, t, tx, failedJobRow{attempts: dlqMaxAttempts, failedAt: farPast})
				unknown := insertFailedJob(ctx, t, tx, failedJobRow{eventType: "no.such.event", failedAt: farPast})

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
				So(retried, ShouldNotBeNil)
				So(*retried, ShouldEqual, "retried_successfully")

				_, _, resolvedAttempts := note(alreadyResolved)
				So(resolvedAttempts, ShouldEqual, 1)

				ceilingNote, ceilingResolved, ceilingAttempts := note(atCeiling)
				So(ceilingNote, ShouldBeNil)
				So(ceilingResolved, ShouldBeFalse)
				So(ceilingAttempts, ShouldEqual, dlqMaxAttempts)

				unknownNote, unknownResolved, _ := note(unknown)
				So(unknownResolved, ShouldBeTrue)
				So(unknownNote, ShouldNotBeNil)
				So(*unknownNote, ShouldEqual, "max_retries_exceeded")
			})
		})
	})
}

func TestDLQPersistInheritsRetriedAttempts_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a job that the DLQ retry has published again", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			dlq := NewDLQ(tx, testutil.NewTestLogger())
			persist := func(attempts int) (stored int) {
				payload := map[string]string{"id": "inherit-1", "raw_token": "secret"}
				So(dlq.Persist(ctx, "user.registered", "user", payload, errors.New("boom"), attempts), ShouldBeNil)
				So(tx.QueryRow(ctx, `SELECT attempt_count FROM failed_jobs WHERE payload_json->>'id' = 'inherit-1' AND resolution_note IS DISTINCT FROM 'retried_successfully'`).Scan(&stored), ShouldBeNil)
				return stored
			}
			retried := func() {
				_, err := tx.Exec(ctx, `UPDATE failed_jobs SET resolved_at = now(), resolution_note = 'retried_successfully', payload_json = payload_json - 'raw_token' WHERE resolved_at IS NULL AND payload_json->>'id' = 'inherit-1'`)
				So(err, ShouldBeNil)
			}

			Convey("The next failure adds to the earlier attempts until the ceiling", func() {
				So(persist(attemptsCount), ShouldEqual, attemptsCount)
				retried()
				So(persist(attemptsCount), ShouldEqual, dlqMaxAttempts)
			})

			Convey("A failure that used no attempt still counts one", func() {
				So(persist(0), ShouldEqual, 0)
				retried()
				So(persist(0), ShouldEqual, 1)
			})
		})
	})
}
