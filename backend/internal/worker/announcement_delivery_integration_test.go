//go:build integration

package worker

import (
	"context"
	"testing"

	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"

	. "github.com/smartystreets/goconvey/convey"
)

func TestAnnouncementDeliveryPollerGetList_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a pending announcement_email_deliveries row backed by real Postgres", t, func() {
		Convey("When the recipient has a user_profiles row, getList scans successfully", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				userID := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "delivery-poller"))
				insertUserProfile(ctx, t, tx, userID, "Jane")
				announcementID := insertTestAnnouncement(t, tx, userID)
				insertAnnouncementDelivery(t, tx, announcementID, userID, "pending", nil)

				p := NewAnnouncementDeliveryPoller(tx, nil, testutil.NewTestLogger(), nil)
				entries, err := p.getList(ctx)

				So(err, ShouldBeNil)
				So(entries, ShouldHaveLength, 1)
				So(entries[0].EventType, ShouldEqual, events.EventAnnouncementDeliver)
			})
		})

		// user_profiles may have no row or a NULL first_name; COALESCE(up.first_name, '') keeps the scan into a plain string working.
		Convey("When the recipient has no user_profiles row, getList still scans (empty first name)", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				userID := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "delivery-poller-noprofile"))
				announcementID := insertTestAnnouncement(t, tx, userID)
				insertAnnouncementDelivery(t, tx, announcementID, userID, "pending", nil)

				p := NewAnnouncementDeliveryPoller(tx, nil, testutil.NewTestLogger(), nil)
				entries, err := p.getList(ctx)

				So(err, ShouldBeNil)
				So(entries, ShouldHaveLength, 1)
			})
		})
	})
}

func TestAnnouncementDeliveryPollerPoll_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a pending delivery row backed by real Postgres", t, func() {
		Convey("When poll runs successfully, the row is marked sent", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				userID := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "delivery-poller-poll"))
				insertUserProfile(ctx, t, tx, userID, "Jane")
				announcementID := insertTestAnnouncement(t, tx, userID)
				deliveryID := insertAnnouncementDelivery(t, tx, announcementID, userID, "pending", nil)

				publisher := &mockPublisher{publish: func(_ context.Context, _ events.EventType, _ any) error { return nil }}
				p := NewAnnouncementDeliveryPoller(tx, publisher, testutil.NewTestLogger(), testutil.NoopTransactor{})

				p.poll(ctx)

				var status string
				err := tx.QueryRow(ctx, `SELECT status FROM announcement_email_deliveries WHERE id = $1`, deliveryID).Scan(&status)
				So(err, ShouldBeNil)
				So(status, ShouldEqual, "sent")
			})
		})
	})
}

func TestAnnouncementDeliveryPollerPublishFailure_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a pending delivery row and a publisher that always fails", t, func() {
		Convey("A failed publish keeps the row pending with the error and one attempt; the last allowed attempt marks it failed", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				userID := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "delivery-poller-fail"))
				announcementID := insertTestAnnouncement(t, tx, userID)
				deliveryID := insertAnnouncementDelivery(t, tx, announcementID, userID, "pending", nil)

				publisher := &mockPublisher{publish: func(_ context.Context, _ events.EventType, _ any) error { return testutil.ErrRedisUnavailable }}
				p := NewAnnouncementDeliveryPoller(tx, publisher, testutil.NewTestLogger(), testutil.NoopTransactor{})
				state := func() (status string, attempts int, lastError *string) {
					So(tx.QueryRow(ctx, `SELECT status, attempt_count, last_error FROM announcement_email_deliveries WHERE id = $1`, deliveryID).
						Scan(&status, &attempts, &lastError), ShouldBeNil)
					return status, attempts, lastError
				}

				p.poll(ctx)

				status, attempts, lastError := state()
				So(status, ShouldEqual, "pending")
				So(attempts, ShouldEqual, 1)
				So(lastError, ShouldNotBeNil)

				_, err := tx.Exec(ctx, `UPDATE announcement_email_deliveries SET attempt_count = $2 WHERE id = $1`, deliveryID, p.maxAttemptsCount-1)
				So(err, ShouldBeNil)

				p.poll(ctx)

				status, attempts, _ = state()
				So(status, ShouldEqual, "failed")
				So(attempts, ShouldEqual, p.maxAttemptsCount)
			})
		})
	})
}

func TestAnnouncementDeliveryPollerEligibility_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	type scenario struct {
		name         string
		prepare      func(ctx context.Context, t *testing.T, tx pgx.Tx, userID, announcementID string)
		wantSelected bool
	}
	exec := func(ctx context.Context, t *testing.T, tx pgx.Tx, sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("exec %q: %v", sql, err)
		}
	}
	scenarios := []scenario{
		{"an active, opted-in recipient is selected", func(context.Context, *testing.T, pgx.Tx, string, string) {}, true},
		{"a soft-deleted recipient is skipped", func(ctx context.Context, t *testing.T, tx pgx.Tx, userID, _ string) {
			exec(ctx, t, tx, `UPDATE users SET deleted_at = now() WHERE id = $1`, userID)
		}, false},
		{"a blocked recipient is skipped", func(ctx context.Context, t *testing.T, tx pgx.Tx, userID, _ string) {
			exec(ctx, t, tx, `UPDATE users SET status = 'blocked' WHERE id = $1`, userID)
		}, false},
		{"a recipient who opted out of announcements is skipped for a platform announcement", func(ctx context.Context, t *testing.T, tx pgx.Tx, userID, _ string) {
			insertNotificationPreferences(ctx, t, tx, userID, false, true)
		}, false},
		{"a recipient who opted out still gets a course announcement, which is mandatory", func(ctx context.Context, t *testing.T, tx pgx.Tx, userID, announcementID string) {
			insertNotificationPreferences(ctx, t, tx, userID, false, true)
			exec(ctx, t, tx, `UPDATE announcements SET entity_type = 'course', entity_id = gen_random_uuid() WHERE id = $1`, announcementID)
		}, true},
	}

	Convey("Given a pending delivery whose recipient may have changed since the fan-out", t, func() {
		for _, sc := range scenarios {
			Convey(sc.name, func() {
				testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
					userID := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "delivery-eligibility"))
					announcementID := insertTestAnnouncement(t, tx, userID)
					deliveryID := insertAnnouncementDelivery(t, tx, announcementID, userID, "pending", nil)
					sc.prepare(ctx, t, tx, userID, announcementID)

					ids := selectedDeliveryIDs(ctx, t, tx)

					if sc.wantSelected {
						So(ids, ShouldContain, deliveryID)
					} else {
						So(ids, ShouldNotContain, deliveryID)
					}
				})
			})
		}
	})
}

// selectedDeliveryIDs returns the ids of the deliveries the poller would publish now.
func selectedDeliveryIDs(ctx context.Context, t *testing.T, tx pgx.Tx) []string {
	t.Helper()

	entries, err := NewAnnouncementDeliveryPoller(tx, nil, testutil.NewTestLogger(), nil).getList(ctx)
	if err != nil {
		t.Fatalf("getList: %v", err)
	}

	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID)
	}

	return ids
}
