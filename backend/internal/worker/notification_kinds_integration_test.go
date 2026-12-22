//go:build integration

package worker

import (
	"context"
	"errors"
	"testing"

	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

type notificationKinder interface {
	notificationKind() string
}

// registeredNotificationKinds returns the notifications.kind of every worker registered in NewEmailWorkers that records one.
func registeredNotificationKinds(t *testing.T) []string {
	t.Helper()

	var kinds []string
	for _, w := range NewEmailWorkers(EmailDeps{QueryRunner: nil, Redis: nil, Logger: testutil.NewTestLogger(), Mailer: nil, BaseURL: "https://example.com"}) {
		k, ok := w.(notificationKinder)
		if !ok {
			t.Fatalf("%T does not expose notificationKind", w)
		}
		if kind := k.notificationKind(); kind != "" {
			kinds = append(kinds, kind)
		}
	}

	return kinds
}

func insertKind(ctx context.Context, tx pgx.Tx, userID, kind string) error {
	_, err := tx.Exec(ctx, queryInsertEmailNotification, userID, kind, deliverySent, `{}`, nil)

	return err //nolint:wrapcheck // the raw error is what the test inspects
}

// recordNotification only logs a rejected insert, so a kind missing from notifications_kind_check would drop every
// record silently; this checks each registered worker's kind against the real CHECK.
func TestEmailWorkersNotificationKinds_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given every email worker registered in NewEmailWorkers", t, func() {
		kinds := registeredNotificationKinds(t)

		Convey("Eleven workers record a notification, including all four booking kinds, the reminder and the failed-job alerts", func() {
			So(kinds, ShouldHaveLength, 11)
			So(kinds, ShouldContain, "reminder")
			So(kinds, ShouldContain, "consultation_booked_admin")
			So(kinds, ShouldContain, "booking_created")
			So(kinds, ShouldContain, "booking_rescheduled")
			So(kinds, ShouldContain, "booking_cancelled")
		})

		Convey("Every kind they record is accepted by notifications_kind_check", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				userID := testutil.InsertRandomTestUser(t, tx)

				for _, kind := range kinds {
					So(insertKind(ctx, tx, userID, kind), ShouldBeNil)
				}
			})
		})
	})
}

func TestNotificationKindsNarrowed_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given notifications_kind_check as narrowed by migration 000021", t, func() {
		Convey("Kinds nothing writes any more are rejected", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				userID := testutil.InsertRandomTestUser(t, tx)

				for _, kind := range []string{"booking_confirmed", "admin_message", "new_content", "re_engagement", "announcement_sent"} {
					// A failed statement aborts the transaction, so each attempt runs in its own savepoint.
					savepoint, err := tx.Begin(ctx)
					So(err, ShouldBeNil)

					var pgErr *pgconn.PgError
					So(errors.As(insertKind(ctx, savepoint, userID, kind), &pgErr), ShouldBeTrue)
					So(pgErr.ConstraintName, ShouldEqual, "notifications_kind_check")
					So(savepoint.Rollback(ctx), ShouldBeNil)
				}
			})
		})

		Convey("Kinds reserved for later phases are accepted", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				userID := testutil.InsertRandomTestUser(t, tx)

				for _, kind := range []string{"reminder", "failed_job_alert", "support_message_admin", "payment_confirmed", "refund_processed"} {
					So(insertKind(ctx, tx, userID, kind), ShouldBeNil)
				}
			})
		})
	})
}
