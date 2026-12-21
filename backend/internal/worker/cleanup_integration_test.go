//go:build integration

package worker

import (
	"context"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/shared/testutil"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

func announcementDeliveryRowExists(t *testing.T, q db.QueryRunner, id string) bool {
	t.Helper()

	var exists bool
	if err := q.QueryRow(context.Background(),
		`SELECT EXISTS(SELECT 1 FROM announcement_email_deliveries WHERE id = $1)`, id).Scan(&exists); err != nil {
		t.Fatalf("announcementDeliveryRowExists: %v", err)
	}
	return exists
}

func seedAnnouncementDelivery(t *testing.T, tx pgx.Tx, status string, age time.Duration) string {
	t.Helper()

	userID := testutil.InsertRandomTestUser(t, tx)
	announcementID := insertTestAnnouncement(t, tx, userID)
	updatedAt := time.Now().Add(-age)
	return insertAnnouncementDelivery(t, tx, announcementID, userID, status, &updatedAt)
}

func TestAnnouncementCleanUpWorkerPoll_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given announcement_email_deliveries rows backed by real Postgres", t, func() {
		Convey("When a sent row is older than the 7-day retention window", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewAnnouncementCleanUpWorker(tx, testutil.NewTestLogger(), 24*time.Hour)
				id := seedAnnouncementDelivery(t, tx, "sent", 8*24*time.Hour)

				w.poll(ctx)

				So(announcementDeliveryRowExists(t, tx, id), ShouldBeFalse)
			})
		})

		Convey("When a failed row is older than the 7-day retention window", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewAnnouncementCleanUpWorker(tx, testutil.NewTestLogger(), 24*time.Hour)
				id := seedAnnouncementDelivery(t, tx, "failed", 8*24*time.Hour)

				w.poll(ctx)

				So(announcementDeliveryRowExists(t, tx, id), ShouldBeFalse)
			})
		})

		Convey("When a sent row is within the 7-day retention window", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewAnnouncementCleanUpWorker(tx, testutil.NewTestLogger(), 24*time.Hour)
				id := seedAnnouncementDelivery(t, tx, "sent", 24*time.Hour)

				w.poll(ctx)

				So(announcementDeliveryRowExists(t, tx, id), ShouldBeTrue)
			})
		})

		Convey("When a pending row is old, poll leaves it untouched (only sent/failed are retention-eligible)", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewAnnouncementCleanUpWorker(tx, testutil.NewTestLogger(), 24*time.Hour)
				id := seedAnnouncementDelivery(t, tx, "pending", 8*24*time.Hour)

				w.poll(ctx)

				So(announcementDeliveryRowExists(t, tx, id), ShouldBeTrue)
			})
		})
	})
}

func TestAuthCleanupWorkers_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given expired and live token and session rows", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			userID := testutil.InsertRandomTestUser(t, tx)
			past := time.Now().Add(-48 * time.Hour)
			expired := time.Now().Add(-24 * time.Hour)
			live := time.Now().Add(24 * time.Hour)

			insertToken := func(hash string, expiresAt time.Time) string {
				var id string
				err := tx.QueryRow(ctx,
					`INSERT INTO email_verification_tokens (user_id, token_hash, expires_at, created_at)
					 VALUES ($1, $2, $3, $4) RETURNING id`, userID, hash, expiresAt, past).Scan(&id)
				So(err, ShouldBeNil)
				return id
			}
			exists := func(table, id string) bool {
				var n int
				So(tx.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE id = $1", id).Scan(&n), ShouldBeNil)
				return n == 1
			}

			expiredTokenID := insertToken("expired-token-hash", expired)
			liveTokenID := insertToken("live-token-hash", live)

			Convey("the token cleanup removes only expired tokens", func() {
				for _, w := range NewTokenCleanupWorkers(tx, testutil.NewTestLogger(), time.Hour) {
					w.(*CleanupWorker[TokenCleanupWorker]).poll(ctx)
				}

				So(exists("email_verification_tokens", expiredTokenID), ShouldBeFalse)
				So(exists("email_verification_tokens", liveTokenID), ShouldBeTrue)
			})

			Convey("the session cleanup keeps recently expired sessions and removes old ones", func() {
				insertSession := func(hash string, createdAt, expiresAt time.Time) string {
					var id string
					err := tx.QueryRow(ctx,
						`INSERT INTO user_sessions (user_id, refresh_hash, expires_at, created_at)
						 VALUES ($1, $2, $3, $4) RETURNING id`, userID, hash, expiresAt, createdAt).Scan(&id)
					So(err, ShouldBeNil)
					return id
				}
				longAgo := time.Now().Add(-90 * 24 * time.Hour)
				oldID := insertSession("old-session-hash", longAgo, longAgo.Add(time.Hour))
				recentID := insertSession("recent-session-hash", past, expired)

				NewSessionCleanupWorker(tx, testutil.NewTestLogger(), time.Hour).poll(ctx)

				So(exists("user_sessions", oldID), ShouldBeFalse)
				So(exists("user_sessions", recentID), ShouldBeTrue)
			})
		})
	})
}

func insertOutboxRowWithStatus(t *testing.T, pool db.QueryRunner, eventType events.EventType, status string, publishedAt *time.Time) string {
	t.Helper()

	var id string
	err := pool.QueryRow(context.Background(),
		`INSERT INTO event_outbox (aggregate_type, aggregate_id, event_type, payload_json, status, published_at)
		 VALUES ($1, gen_random_uuid(), $2, $3, $4, $5)
		 RETURNING id`,
		"outbox_integration_test", string(eventType), `{}`, status, publishedAt,
	).Scan(&id)
	if err != nil {
		t.Fatalf("insertOutboxRowWithStatus: %v", err)
	}

	return id
}

func outboxRowExists(t *testing.T, pool db.QueryRunner, id string) bool {
	t.Helper()

	var exists bool
	if err := pool.QueryRow(context.Background(),
		`SELECT EXISTS(SELECT 1 FROM event_outbox WHERE id = $1)`, id).Scan(&exists); err != nil {
		t.Fatalf("outboxRowExists: %v", err)
	}

	return exists
}

func TestOutboxCleanupWorkerPoll_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)
	w := NewOutboxCleanupWorker(pool, testutil.NewTestLogger(), 24*time.Hour)

	Convey("Given event_outbox rows backed by real Postgres", t, func() {
		Convey("When a published row is older than the 7-day retention window", func() {
			old := time.Now().Add(-8 * 24 * time.Hour)
			id := insertOutboxRowWithStatus(t, pool, events.EventUserRegistered, "published", &old)
			t.Cleanup(func() {
				pool.Exec(context.Background(), `DELETE FROM event_outbox WHERE id = $1`, id) //nolint:errcheck // best-effort cleanup
			})

			w.poll(context.Background())

			So(outboxRowExists(t, pool, id), ShouldBeFalse)
		})

		Convey("When a published row is within the 7-day retention window", func() {
			recent := time.Now().Add(-1 * 24 * time.Hour)
			id := insertOutboxRowWithStatus(t, pool, events.EventUserRegistered, "published", &recent)
			t.Cleanup(func() {
				pool.Exec(context.Background(), `DELETE FROM event_outbox WHERE id = $1`, id) //nolint:errcheck // best-effort cleanup
			})

			w.poll(context.Background())

			So(outboxRowExists(t, pool, id), ShouldBeTrue)
		})

		Convey("When a pending row has no published_at, poll leaves it untouched", func() {
			id := insertOutboxRowWithStatus(t, pool, events.EventUserRegistered, "pending", nil)
			t.Cleanup(func() {
				pool.Exec(context.Background(), `DELETE FROM event_outbox WHERE id = $1`, id) //nolint:errcheck // best-effort cleanup
			})

			w.poll(context.Background())

			So(outboxRowExists(t, pool, id), ShouldBeTrue)
		})
	})
}
