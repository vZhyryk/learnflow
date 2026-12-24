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

var rowExistsQueries = map[string]string{
	"announcement_email_deliveries": "SELECT EXISTS(SELECT 1 FROM announcement_email_deliveries WHERE id = $1)",
	"email_verification_tokens":     "SELECT EXISTS(SELECT 1 FROM email_verification_tokens WHERE id = $1)",
	"event_outbox":                  "SELECT EXISTS(SELECT 1 FROM event_outbox WHERE id = $1)",
	"notifications":                 "SELECT EXISTS(SELECT 1 FROM notifications WHERE id = $1)",
	"user_sessions":                 "SELECT EXISTS(SELECT 1 FROM user_sessions WHERE id = $1)",
}

func rowExists(t *testing.T, q db.QueryRunner, table, id string) bool {
	t.Helper()

	query, ok := rowExistsQueries[table]
	if !ok {
		t.Fatalf("rowExists: no query for table %q", table)
	}

	var exists bool
	if err := q.QueryRow(context.Background(), query, id).Scan(&exists); err != nil {
		t.Fatalf("rowExists %s: %v", table, err)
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

func TestAnnouncementCleanUpWorkerPendingRows_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given pending deliveries that the poller can no longer pick up", t, func() {
		Convey("A stale one whose recipient was deleted is removed, a recent one and a stale deliverable one are kept", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewAnnouncementCleanUpWorker(tx, testutil.NewTestLogger(), 24*time.Hour)
				staleOrphan := seedAnnouncementDelivery(t, tx, "pending", 8*24*time.Hour)
				recentOrphan := seedAnnouncementDelivery(t, tx, "pending", time.Hour)
				staleDeliverable := seedAnnouncementDelivery(t, tx, "pending", 8*24*time.Hour)
				for _, id := range []string{staleOrphan, recentOrphan} {
					_, err := tx.Exec(ctx, `UPDATE users SET deleted_at = now() WHERE id = (SELECT user_id FROM announcement_email_deliveries WHERE id = $1)`, id)
					So(err, ShouldBeNil)
				}

				w.poll(ctx)

				So(rowExists(t, tx, "announcement_email_deliveries", staleOrphan), ShouldBeFalse)
				So(rowExists(t, tx, "announcement_email_deliveries", recentOrphan), ShouldBeTrue)
				So(rowExists(t, tx, "announcement_email_deliveries", staleDeliverable), ShouldBeTrue)
			})
		})

		Convey("A stale one of an expired announcement is removed", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewAnnouncementCleanUpWorker(tx, testutil.NewTestLogger(), 24*time.Hour)
				expired := seedAnnouncementDelivery(t, tx, "pending", 8*24*time.Hour)
				_, err := tx.Exec(ctx, `UPDATE announcements SET expires_at = now() - interval '1 minute'
					WHERE id = (SELECT announcement_id FROM announcement_email_deliveries WHERE id = $1)`, expired)
				So(err, ShouldBeNil)

				w.poll(ctx)

				So(rowExists(t, tx, "announcement_email_deliveries", expired), ShouldBeFalse)
			})
		})
	})
}

func TestAnnouncementCleanUpWorkerPoll_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given announcement_email_deliveries rows backed by real Postgres", t, func() {
		Convey("When a sent row is older than the 7-day retention window", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewAnnouncementCleanUpWorker(tx, testutil.NewTestLogger(), 24*time.Hour)
				id := seedAnnouncementDelivery(t, tx, "sent", 8*24*time.Hour)

				w.poll(ctx)

				So(rowExists(t, tx, "announcement_email_deliveries", id), ShouldBeFalse)
			})
		})

		Convey("When a failed row is older than the 7-day retention window", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewAnnouncementCleanUpWorker(tx, testutil.NewTestLogger(), 24*time.Hour)
				id := seedAnnouncementDelivery(t, tx, "failed", 8*24*time.Hour)

				w.poll(ctx)

				So(rowExists(t, tx, "announcement_email_deliveries", id), ShouldBeFalse)
			})
		})

		Convey("When a sent row is within the 7-day retention window", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewAnnouncementCleanUpWorker(tx, testutil.NewTestLogger(), 24*time.Hour)
				id := seedAnnouncementDelivery(t, tx, "sent", 24*time.Hour)

				w.poll(ctx)

				So(rowExists(t, tx, "announcement_email_deliveries", id), ShouldBeTrue)
			})
		})

		Convey("When a pending row is old, poll leaves it untouched (only sent/failed are retention-eligible)", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewAnnouncementCleanUpWorker(tx, testutil.NewTestLogger(), 24*time.Hour)
				id := seedAnnouncementDelivery(t, tx, "pending", 8*24*time.Hour)

				w.poll(ctx)

				So(rowExists(t, tx, "announcement_email_deliveries", id), ShouldBeTrue)
			})
		})
	})
}

type authCleanupFixture struct {
	ctx     context.Context
	tx      pgx.Tx
	userID  string
	past    time.Time
	expired time.Time
	live    time.Time
}

func newAuthCleanupFixture(ctx context.Context, t *testing.T, tx pgx.Tx) *authCleanupFixture {
	return &authCleanupFixture{
		ctx:     ctx,
		tx:      tx,
		userID:  testutil.InsertRandomTestUser(t, tx),
		past:    time.Now().Add(-48 * time.Hour),
		expired: time.Now().Add(-24 * time.Hour),
		live:    time.Now().Add(24 * time.Hour),
	}
}

func (f *authCleanupFixture) insertToken(hash string, expiresAt time.Time) string {
	var id string
	err := f.tx.QueryRow(f.ctx,
		`INSERT INTO email_verification_tokens (user_id, token_hash, expires_at, created_at)
		 VALUES ($1, $2, $3, $4) RETURNING id`, f.userID, hash, expiresAt, f.past).Scan(&id)
	So(err, ShouldBeNil)

	return id
}

func (f *authCleanupFixture) insertSession(hash string, createdAt, expiresAt time.Time) string {
	var id string
	err := f.tx.QueryRow(f.ctx,
		`INSERT INTO user_sessions (user_id, refresh_hash, expires_at, created_at)
		 VALUES ($1, $2, $3, $4) RETURNING id`, f.userID, hash, expiresAt, createdAt).Scan(&id)
	So(err, ShouldBeNil)

	return id
}

func TestTokenCleanupWorkers_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given expired and live token rows", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			f := newAuthCleanupFixture(ctx, t, tx)
			expiredTokenID := f.insertToken("expired-token-hash", f.expired)
			liveTokenID := f.insertToken("live-token-hash", f.live)

			Convey("the token cleanup removes only expired tokens", func() {
				for _, w := range NewTokenCleanupWorkers(tx, testutil.NewTestLogger(), time.Hour) {
					cleanup, ok := w.(*CleanupWorker[TokenCleanupWorker])
					So(ok, ShouldBeTrue)
					cleanup.poll(ctx)
				}

				So(rowExists(t, f.tx, "email_verification_tokens", expiredTokenID), ShouldBeFalse)
				So(rowExists(t, f.tx, "email_verification_tokens", liveTokenID), ShouldBeTrue)
			})
		})
	})
}

func TestSessionCleanupWorker_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given old and recently expired session rows", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			f := newAuthCleanupFixture(ctx, t, tx)
			longAgo := time.Now().Add(-90 * 24 * time.Hour)
			oldID := f.insertSession("old-session-hash", longAgo, longAgo.Add(time.Hour))
			recentID := f.insertSession("recent-session-hash", f.past, f.expired)

			Convey("the session cleanup keeps recently expired sessions and removes old ones", func() {
				NewSessionCleanupWorker(tx, testutil.NewTestLogger(), time.Hour).poll(ctx)

				So(rowExists(t, f.tx, "user_sessions", oldID), ShouldBeFalse)
				So(rowExists(t, f.tx, "user_sessions", recentID), ShouldBeTrue)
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

func TestOutboxCleanupWorkerPoll_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given event_outbox rows backed by real Postgres", t, func() {
		Convey("When a published row is older than the 7-day retention window", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewOutboxCleanupWorker(tx, testutil.NewTestLogger(), 24*time.Hour)
				old := time.Now().Add(-8 * 24 * time.Hour)
				id := insertOutboxRowWithStatus(t, tx, events.EventUserRegistered, "published", &old)

				w.poll(ctx)

				So(rowExists(t, tx, "event_outbox", id), ShouldBeFalse)
			})
		})

		Convey("When a published row is within the 7-day retention window", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewOutboxCleanupWorker(tx, testutil.NewTestLogger(), 24*time.Hour)
				recent := time.Now().Add(-1 * 24 * time.Hour)
				id := insertOutboxRowWithStatus(t, tx, events.EventUserRegistered, "published", &recent)

				w.poll(ctx)

				So(rowExists(t, tx, "event_outbox", id), ShouldBeTrue)
			})
		})

		Convey("When a pending row has no published_at, poll leaves it untouched", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				w := NewOutboxCleanupWorker(tx, testutil.NewTestLogger(), 24*time.Hour)
				id := insertOutboxRowWithStatus(t, tx, events.EventUserRegistered, "pending", nil)

				w.poll(ctx)

				So(rowExists(t, tx, "event_outbox", id), ShouldBeTrue)
			})
		})
	})
}

func TestNotificationCleanupWorkerPoll_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	insert := func(ctx context.Context, tx pgx.Tx, userID, channel string, age time.Duration) string {
		var id string
		So(tx.QueryRow(ctx,
			`INSERT INTO notifications (user_id, kind, channel, delivery_status, created_at) VALUES ($1, 'reminder', $2, 'sent', $3) RETURNING id`,
			userID, channel, time.Now().Add(-age)).Scan(&id), ShouldBeNil)

		return id
	}

	Convey("Given email and in-app notifications of different ages", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			w := NewNotificationCleanupWorker(tx, testutil.NewTestLogger(), 24*time.Hour)
			userID := testutil.InsertRandomTestUser(t, tx)
			oldEmail := insert(ctx, tx, userID, "email", 91*24*time.Hour)
			recentEmail := insert(ctx, tx, userID, "email", 24*time.Hour)
			oldInApp := insert(ctx, tx, userID, "in_app", 91*24*time.Hour)

			w.poll(ctx)

			Convey("Only the email record past the 90-day retention is removed", func() {
				So(rowExists(t, tx, "notifications", oldEmail), ShouldBeFalse)
				So(rowExists(t, tx, "notifications", recentEmail), ShouldBeTrue)
				So(rowExists(t, tx, "notifications", oldInApp), ShouldBeTrue)
			})
		})
	})
}
