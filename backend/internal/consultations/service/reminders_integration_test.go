//go:build integration

package consultationsservice

import (
	"context"
	"testing"
	"time"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

func (f *bookedFixture) reminderTimes(hoursBefore int) []time.Time {
	rows, err := f.pool.Query(context.Background(), `SELECT DISTINCT remind_at FROM booking_reminders WHERE booking_id = $1 AND hours_before = $2 AND status = 'pending'`, f.bookingID, hoursBefore)
	So(err, ShouldBeNil)
	defer rows.Close()

	var got []time.Time
	for rows.Next() {
		var at time.Time
		So(rows.Scan(&at), ShouldBeNil)
		got = append(got, at)
	}
	So(rows.Err(), ShouldBeNil)

	return got
}

func (f *bookedFixture) pendingReminders(t *testing.T) int {
	return testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM booking_reminders WHERE booking_id = $1 AND status = 'pending'`, f.bookingID)
}

func TestBookingRemindersLifecycle_Integration(t *testing.T) {
	Convey("Given a committed booking made years ahead and a real transactor", t, func() {
		f := newBookedFixture(t)
		ctx := context.Background()

		Convey("Creating it plans the 24 h and 3 h reminders for the client and the consultant", func() {
			So(f.pendingReminders(t), ShouldEqual, 4)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM booking_reminders WHERE booking_id = $1 AND recipient_id = $2 AND recipient_role = 'client'`, f.bookingID, f.owner), ShouldEqual, 2)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM booking_reminders WHERE booking_id = $1 AND recipient_id = $2 AND recipient_role = 'consultant'`, f.bookingID, f.consultantID), ShouldEqual, 2)

			startsAt := time.Date(2041, 5, 1, 10, 0, 0, 0, f.svc.schedule.Location)
			So(f.reminderTimes(24), ShouldHaveLength, 1)
			So(f.reminderTimes(3), ShouldHaveLength, 1)
			So(f.reminderTimes(24)[0].Equal(startsAt.Add(-24*time.Hour)), ShouldBeTrue)
			So(f.reminderTimes(3)[0].Equal(startsAt.Add(-3*time.Hour)), ShouldBeTrue)
		})

		Convey("Rescheduling moves the pending reminders to the new time", func() {
			newSlot := testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, "2041-05-02", "12:00", "available")

			So(f.svc.RescheduleBooking(ctx, consultationsdomain.RescheduleBookingRequest{BookingID: f.bookingID, UserID: f.owner, SlotID: newSlot}), ShouldBeNil)

			So(f.pendingReminders(t), ShouldEqual, 4)
			startsAt := time.Date(2041, 5, 2, 12, 0, 0, 0, f.svc.schedule.Location)
			So(f.reminderTimes(24), ShouldHaveLength, 1)
			So(f.reminderTimes(3), ShouldHaveLength, 1)
			So(f.reminderTimes(24)[0].Equal(startsAt.Add(-24*time.Hour)), ShouldBeTrue)
			So(f.reminderTimes(3)[0].Equal(startsAt.Add(-3*time.Hour)), ShouldBeTrue)
		})

		Convey("Cancelling by the client drops the pending reminders", func() {
			So(f.svc.CancelBookingByUser(ctx, f.bookingID, f.owner), ShouldBeNil)

			So(f.pendingReminders(t), ShouldEqual, 0)
		})

		Convey("Cancelling by the consultant drops them too", func() {
			So(f.svc.CancelBookingByAdmin(ctx, f.bookingID, f.consultantID), ShouldBeNil)

			So(f.pendingReminders(t), ShouldEqual, 0)
		})

		Convey("A reminder already sent stays after the booking is cancelled", func() {
			_, err := f.pool.Exec(ctx, `UPDATE booking_reminders SET status = 'sent' WHERE booking_id = $1 AND hours_before = 24`, f.bookingID)
			So(err, ShouldBeNil)

			So(f.svc.CancelBookingByUser(ctx, f.bookingID, f.owner), ShouldBeNil)

			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM booking_reminders WHERE booking_id = $1`, f.bookingID), ShouldEqual, 2)
		})
	})
}
