//go:build integration

package consultationsrepository

import (
	"context"
	"testing"
	"time"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

type storedReminder struct {
	recipientID, role, status string
	hoursBefore               int
}

func storedReminders(ctx context.Context, tx pgx.Tx, bookingID string) []storedReminder {
	rows, err := tx.Query(ctx, `SELECT recipient_id, recipient_role, status, hours_before FROM booking_reminders WHERE booking_id = $1 ORDER BY hours_before DESC, recipient_role`, bookingID)
	So(err, ShouldBeNil)
	defer rows.Close()

	var got []storedReminder
	for rows.Next() {
		var r storedReminder
		So(rows.Scan(&r.recipientID, &r.role, &r.status, &r.hoursBefore), ShouldBeNil)
		got = append(got, r)
	}
	So(rows.Err(), ShouldBeNil)

	return got
}

func reminderPlans(startsAt time.Time, hours ...int) []consultationsdomain.ReminderPlan {
	plans := make([]consultationsdomain.ReminderPlan, len(hours))
	for i, h := range hours {
		remindAt := startsAt.Add(-time.Duration(h) * time.Hour)
		plans[i] = consultationsdomain.ReminderPlan{HoursBefore: h, RemindAt: remindAt, SendUntil: remindAt.Add(time.Hour)}
	}

	return plans
}

func TestReplaceReminders_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a stored booking of a client with a consultant", t, func() {
		Convey("ReplaceReminders plans every reminder for both recipients", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				clientID, consultantID := testutil.InsertRandomTestUser(t, tx), testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, clientID, consultantID, "2031-05-01")

				So(repo.ReplaceReminders(ctx, booking.ID, clientID, consultantID, reminderPlans(booking.ScheduledAt, 24, 3)), ShouldBeNil)

				So(storedReminders(ctx, tx, booking.ID), ShouldResemble, []storedReminder{
					{clientID, "client", "pending", 24}, {consultantID, "consultant", "pending", 24},
					{clientID, "client", "pending", 3}, {consultantID, "consultant", "pending", 3},
				})
			})
		})

		Convey("Replacing drops the old pending reminders, so a move to a later time leaves only the new ones", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				clientID, consultantID := testutil.InsertRandomTestUser(t, tx), testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, clientID, consultantID, "2031-05-01")
				So(repo.ReplaceReminders(ctx, booking.ID, clientID, consultantID, reminderPlans(booking.ScheduledAt, 24, 3)), ShouldBeNil)

				So(repo.ReplaceReminders(ctx, booking.ID, clientID, consultantID, reminderPlans(booking.ScheduledAt.Add(72*time.Hour), 3)), ShouldBeNil)

				So(storedReminders(ctx, tx, booking.ID), ShouldResemble, []storedReminder{
					{clientID, "client", "pending", 3}, {consultantID, "consultant", "pending", 3},
				})
			})
		})

		Convey("Without plans only the pending reminders are dropped", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				clientID, consultantID := testutil.InsertRandomTestUser(t, tx), testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, clientID, consultantID, "2031-05-01")
				So(repo.ReplaceReminders(ctx, booking.ID, clientID, consultantID, reminderPlans(booking.ScheduledAt, 24, 3)), ShouldBeNil)

				So(repo.ReplaceReminders(ctx, booking.ID, clientID, consultantID, nil), ShouldBeNil)

				So(storedReminders(ctx, tx, booking.ID), ShouldBeEmpty)
			})
		})

		Convey("A sent reminder survives replacing and cancelling, and planning it again does not duplicate it", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				clientID, consultantID := testutil.InsertRandomTestUser(t, tx), testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, clientID, consultantID, "2031-05-01")
				plans := reminderPlans(booking.ScheduledAt, 24)
				So(repo.ReplaceReminders(ctx, booking.ID, clientID, consultantID, plans), ShouldBeNil)
				_, err := tx.Exec(ctx, `UPDATE booking_reminders SET status = 'sent' WHERE booking_id = $1`, booking.ID)
				So(err, ShouldBeNil)

				So(repo.ReplaceReminders(ctx, booking.ID, clientID, consultantID, plans), ShouldBeNil)
				So(repo.CancelReminders(ctx, booking.ID), ShouldBeNil)

				So(storedReminders(ctx, tx, booking.ID), ShouldResemble, []storedReminder{
					{clientID, "client", "sent", 24}, {consultantID, "consultant", "sent", 24},
				})
			})
		})

		Convey("CancelReminders drops the pending reminders of that booking only", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				clientID, consultantID := testutil.InsertRandomTestUser(t, tx), testutil.InsertRandomTestUser(t, tx)
				first := newStoredBooking(ctx, t, repo, tx, clientID, consultantID, "2031-05-01")
				second := newStoredBooking(ctx, t, repo, tx, clientID, consultantID, "2031-05-02")
				for _, b := range []*consultationsdomain.Booking{first, second} {
					So(repo.ReplaceReminders(ctx, b.ID, clientID, consultantID, reminderPlans(b.ScheduledAt, 3)), ShouldBeNil)
				}

				So(repo.CancelReminders(ctx, first.ID), ShouldBeNil)

				So(storedReminders(ctx, tx, first.ID), ShouldBeEmpty)
				So(storedReminders(ctx, tx, second.ID), ShouldHaveLength, 2)
			})
		})
	})
}
