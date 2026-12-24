//go:build integration

package worker

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	. "github.com/smartystreets/goconvey/convey"
)

type reminderFixture struct {
	clientID, consultantID, bookingID string
	clientReminderID                  string
	consultantReminderID              string
}

var (
	reminderDue  = [2]string{"now() - interval '1 minute'", "now() + interval '1 hour'"}
	reminderLate = [2]string{"now() - interval '3 hours'", "now() - interval '1 hour'"}
	reminderSoon = [2]string{"now() + interval '1 hour'", "now() + interval '2 hours'"}
)

// insertReminderFixture stores a booking of Bob with consultant Anna and one 24 h reminder per recipient; window is the
// remind_at / send_until pair as SQL expressions.
func insertReminderFixture(ctx context.Context, t *testing.T, tx pgx.Tx, status string, window [2]string) reminderFixture {
	t.Helper()

	var f reminderFixture
	f.clientID, f.consultantID = testutil.InsertRandomTestUser(t, tx), testutil.InsertRandomTestUser(t, tx)
	testutil.InsertTestUserProfile(t, tx, f.clientID, "Bob", "Kowalski")
	testutil.InsertTestUserProfile(t, tx, f.consultantID, "Anna", "Nowak")
	f.bookingID = testutil.InsertTestConsultationBooking(t, tx, f.clientID, f.consultantID, "2031-05-01", "09:00", status)

	insert := `INSERT INTO booking_reminders (booking_id, recipient_id, recipient_role, hours_before, remind_at, send_until) VALUES ($1, $2, $3, 24, ` + window[0] + `, ` + window[1] + `) RETURNING id`
	So(tx.QueryRow(ctx, insert, f.bookingID, f.clientID, "client").Scan(&f.clientReminderID), ShouldBeNil)
	So(tx.QueryRow(ctx, insert, f.bookingID, f.consultantID, "consultant").Scan(&f.consultantReminderID), ShouldBeNil)

	return f
}

func newReminderPoller(tx pgx.Tx, publisher events.Publisher) *Poller[BookingReminderPoller] {
	return NewBookingReminderPoller(tx, publisher, testutil.NewTestLogger(), testutil.NoopTransactor{}, time.UTC)
}

func TestBookingReminderPollerGetList_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given reminders of a booking backed by real Postgres", t, func() {
		Convey("Due reminders of a confirmed booking go to both parties, each with the other's full name", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				f := insertReminderFixture(ctx, t, tx, "confirmed", reminderDue)

				entries, err := newReminderPoller(tx, nil).getList(ctx)

				So(err, ShouldBeNil)
				So(entries, ShouldHaveLength, 2)
				byID := map[string]PollerEntry[BookingReminderPoller]{entries[0].ID: entries[0], entries[1].ID: entries[1]}

				toClient := byID[f.clientReminderID]
				So(toClient.EventType, ShouldEqual, events.EventBookingUserReminder)
				var clientPayload events.BookingReminderPayload
				So(json.Unmarshal([]byte(toClient.PayloadJSON), &clientPayload), ShouldBeNil)
				So(clientPayload.RecipientID, ShouldEqual, f.clientID)
				So(clientPayload.ClientName, ShouldEqual, "Bob")
				So(clientPayload.ConsultantName, ShouldEqual, "Anna Nowak")
				So(clientPayload.Start, ShouldEqual, "2031-05-01 07:00 (UTC)")
				So(clientPayload.HoursBefore, ShouldEqual, 24)

				toConsultant := byID[f.consultantReminderID]
				So(toConsultant.EventType, ShouldEqual, events.EventBookingAdminReminder)
				var consultantPayload events.BookingReminderPayload
				So(json.Unmarshal([]byte(toConsultant.PayloadJSON), &consultantPayload), ShouldBeNil)
				So(consultantPayload.RecipientID, ShouldEqual, f.consultantID)
				So(consultantPayload.ConsultantName, ShouldEqual, "Anna")
				So(consultantPayload.ClientName, ShouldEqual, "Bob Kowalski")
			})
		})

		Convey("Nothing is due for a booking that is not confirmed", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				for _, status := range []string{"created", "cancelled", "completed", "no_show"} {
					insertReminderFixture(ctx, t, tx, status, reminderDue)
				}

				entries, err := newReminderPoller(tx, nil).getList(ctx)

				So(err, ShouldBeNil)
				So(entries, ShouldBeEmpty)
			})
		})

		Convey("Nothing is due before remind_at or after send_until", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				insertReminderFixture(ctx, t, tx, "confirmed", reminderSoon)
				insertReminderFixture(ctx, t, tx, "confirmed", reminderLate)

				entries, err := newReminderPoller(tx, nil).getList(ctx)

				So(err, ShouldBeNil)
				So(entries, ShouldBeEmpty)
			})
		})

		Convey("A blocked or deleted recipient gets no reminder, the other party still does", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				blocked := insertReminderFixture(ctx, t, tx, "confirmed", reminderDue)
				deleted := insertReminderFixture(ctx, t, tx, "confirmed", reminderDue)
				_, err := tx.Exec(ctx, `UPDATE users SET status = 'blocked' WHERE id = $1`, blocked.clientID)
				So(err, ShouldBeNil)
				_, err = tx.Exec(ctx, `UPDATE users SET deleted_at = now() WHERE id = $1`, deleted.consultantID)
				So(err, ShouldBeNil)

				entries, err := newReminderPoller(tx, nil).getList(ctx)

				So(err, ShouldBeNil)
				var ids []string
				for _, e := range entries {
					ids = append(ids, e.ID)
				}
				So(ids, ShouldHaveLength, 2)
				So(ids, ShouldContain, blocked.consultantReminderID)
				So(ids, ShouldContain, deleted.clientReminderID)
			})
		})

		Convey("A sent reminder is not picked up again", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				f := insertReminderFixture(ctx, t, tx, "confirmed", reminderDue)
				_, err := tx.Exec(ctx, `UPDATE booking_reminders SET status = 'sent' WHERE id = $1`, f.clientReminderID)
				So(err, ShouldBeNil)

				entries, err := newReminderPoller(tx, nil).getList(ctx)

				So(err, ShouldBeNil)
				So(entries, ShouldHaveLength, 1)
				So(entries[0].ID, ShouldEqual, f.consultantReminderID)
			})
		})
	})
}

func TestBookingReminderPollerPoll_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given due reminders of a confirmed booking backed by real Postgres", t, func() {
		Convey("Polling publishes both, marks them sent and leaves an in-app reminder for each recipient", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				f := insertReminderFixture(ctx, t, tx, "confirmed", reminderDue)
				var published []events.EventType
				publisher := &mockPublisher{publish: func(_ context.Context, eventType events.EventType, _ any) error {
					published = append(published, eventType)
					return nil
				}}

				newReminderPoller(tx, publisher).poll(ctx)

				So(published, ShouldHaveLength, 2)
				var sent int
				So(tx.QueryRow(ctx, `SELECT count(*) FROM booking_reminders WHERE booking_id = $1 AND status = 'sent'`, f.bookingID).Scan(&sent), ShouldBeNil)
				So(sent, ShouldEqual, 2)

				for _, userID := range []string{f.clientID, f.consultantID} {
					var kind, channel, status, title, body, payload string
					err := tx.QueryRow(ctx, `SELECT kind, channel, delivery_status, title, body, payload_json::text FROM notifications WHERE user_id = $1`, userID).
						Scan(&kind, &channel, &status, &title, &body, &payload)
					So(err, ShouldBeNil)
					So(kind, ShouldEqual, "reminder")
					So(channel, ShouldEqual, "in_app")
					So(status, ShouldEqual, "sent")
					So(title, ShouldEqual, "Consultation reminder")
					So(body, ShouldEqual, "Your consultation starts in less than 24 hours.")
					So(payload, ShouldEqual, `{"booking_id": "`+f.bookingID+`"}`)
				}

				published = nil
				newReminderPoller(tx, publisher).poll(ctx)
				So(published, ShouldBeEmpty)
			})
		})

		Convey("A rejected publish keeps the reminder pending with a counted attempt, and the third failure ends it", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				f := insertReminderFixture(ctx, t, tx, "confirmed", reminderDue)
				publisher := &mockPublisher{publish: func(context.Context, events.EventType, any) error { return errQueueRejected }}
				poller := newReminderPoller(tx, publisher)

				poller.poll(ctx)

				var status, lastError string
				var attempts int
				So(tx.QueryRow(ctx, `SELECT status, attempt_count, last_error FROM booking_reminders WHERE id = $1`, f.clientReminderID).Scan(&status, &attempts, &lastError), ShouldBeNil)
				So(status, ShouldEqual, "pending")
				So(attempts, ShouldEqual, 1)
				So(lastError, ShouldContainSubstring, "WRONGTYPE")

				poller.poll(ctx)
				poller.poll(ctx)

				So(tx.QueryRow(ctx, `SELECT status, attempt_count, last_error FROM booking_reminders WHERE id = $1`, f.clientReminderID).Scan(&status, &attempts, &lastError), ShouldBeNil)
				So(status, ShouldEqual, "failed")
				So(attempts, ShouldEqual, 3)

				var notifications int
				So(tx.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1`, f.clientID).Scan(&notifications), ShouldBeNil)
				So(notifications, ShouldEqual, 0)
			})
		})
	})
}

func TestBookingReminderCleanup_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given reminders past and within their retention backed by real Postgres", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			old := insertReminderFixture(ctx, t, tx, "confirmed", [2]string{"now() - interval '9 days'", "now() - interval '8 days'"})
			recent := insertReminderFixture(ctx, t, tx, "confirmed", reminderLate)

			NewBookingReminderCleanupWorker(tx, testutil.NewTestLogger(), time.Hour).poll(ctx)

			var oldLeft, recentLeft int
			So(tx.QueryRow(ctx, `SELECT count(*) FROM booking_reminders WHERE booking_id = $1`, old.bookingID).Scan(&oldLeft), ShouldBeNil)
			So(tx.QueryRow(ctx, `SELECT count(*) FROM booking_reminders WHERE booking_id = $1`, recent.bookingID).Scan(&recentLeft), ShouldBeNil)
			So(oldLeft, ShouldEqual, 0)
			So(recentLeft, ShouldEqual, 2)
		})
	})
}

func TestBookingReminderPollerConcurrency_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given committed due reminders and two pollers", t, func() {
		ctx := context.Background()
		setup, err := pool.Begin(ctx)
		So(err, ShouldBeNil)
		f := insertReminderFixture(ctx, t, setup, "confirmed", reminderDue)
		So(setup.Commit(ctx), ShouldBeNil)
		t.Cleanup(func() { deleteReminderFixture(t, pool, f) })

		Convey("The rows one poller holds are skipped by the other", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, first pgx.Tx) {
				held, err := newReminderPoller(first, nil).getList(ctx)
				So(err, ShouldBeNil)
				So(held, ShouldHaveLength, 2)

				testutil.WithTestTx(t, pool, func(ctx context.Context, second pgx.Tx) {
					other, err := newReminderPoller(second, nil).getList(ctx)
					So(err, ShouldBeNil)
					So(other, ShouldBeEmpty)
				})
			})
		})
	})
}

func deleteReminderFixture(t *testing.T, pool *pgxpool.Pool, f reminderFixture) {
	t.Helper()

	ctx := context.Background()
	var slotID, briefID string
	if err := pool.QueryRow(ctx, `SELECT slot_id, brief_id FROM consultation_bookings WHERE id = $1`, f.bookingID).Scan(&slotID, &briefID); err != nil {
		t.Logf("cleanup: %v", err)
		return
	}
	users := []string{f.clientID, f.consultantID}
	for _, stmt := range []struct {
		sql string
		arg any
	}{
		{`DELETE FROM booking_reminders WHERE booking_id = $1`, f.bookingID},
		{`DELETE FROM consultation_bookings WHERE id = $1`, f.bookingID},
		{`DELETE FROM consultation_briefs WHERE id = $1`, briefID},
		{`DELETE FROM consultation_slots WHERE id = $1`, slotID},
		{`DELETE FROM user_profiles WHERE user_id = ANY($1)`, users},
		{`DELETE FROM users WHERE id = ANY($1)`, users},
	} {
		if _, err := pool.Exec(ctx, stmt.sql, stmt.arg); err != nil {
			t.Logf("cleanup: %v", err)
		}
	}
}
