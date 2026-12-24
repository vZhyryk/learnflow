package consultationsservice

import (
	"context"
	"testing"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

func reminderHours(plans []consultationsdomain.ReminderPlan) []int {
	hours := make([]int, len(plans))
	for i, plan := range plans {
		hours[i] = plan.HoursBefore
	}

	return hours
}

func TestCreateBookingPlansReminders(t *testing.T) {
	Convey("Given Bob booking a slot of consultant Anna ten days ahead", t, func() {
		f := newBookingFixture()

		Convey("Both reminders are planned for the new booking, client and consultant", func() {
			_, err := f.svc.CreateBooking(context.Background(), bookingRequest())

			So(err, ShouldBeNil)
			So(f.reminders, ShouldNotBeNil)
			So(f.reminders.bookingID, ShouldEqual, bookingID)
			So(f.reminders.clientID, ShouldEqual, userID)
			So(f.reminders.consultantID, ShouldEqual, consultantID)
			So(reminderHours(f.reminders.plans), ShouldResemble, []int{24, 3})
		})

		Convey("When planning fails, the booking fails with it", func() {
			f.reminderErr = testutil.ErrDBUnexpected

			_, err := f.svc.CreateBooking(context.Background(), bookingRequest())

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.planReminders")
		})
	})
}

func TestRescheduleBookingPlansReminders(t *testing.T) {
	Convey("Given a booking moved to a slot ten days ahead", t, func() {
		f := newActionFixture()
		req := consultationsdomain.RescheduleBookingRequest{BookingID: bookingID, UserID: userID, SlotID: slotB}

		Convey("The reminders are replaced with the ones of the new slot's consultant", func() {
			So(f.svc.RescheduleBooking(context.Background(), req), ShouldBeNil)

			So(f.replaced, ShouldNotBeNil)
			So(f.replaced.bookingID, ShouldEqual, bookingID)
			So(f.replaced.clientID, ShouldEqual, userID)
			So(f.replaced.consultantID, ShouldEqual, consultantID)
			So(reminderHours(f.replaced.plans), ShouldResemble, []int{24, 3})
		})

		Convey("When replacing fails, the move fails with it", func() {
			f.reminderErr = testutil.ErrDBUnexpected

			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
		})
	})
}

func TestCancelBookingDropsReminders(t *testing.T) {
	Convey("Given a confirmed booking of Bob with consultant Anna", t, func() {
		f := newActionFixture()

		Convey("A cancel by the client drops its pending reminders", func() {
			So(f.svc.CancelBookingByUser(context.Background(), bookingID, userID), ShouldBeNil)

			So(f.cancelledReminders, ShouldResemble, []string{bookingID})
		})

		Convey("A cancel by the consultant drops them too", func() {
			So(f.svc.CancelBookingByAdmin(context.Background(), bookingID, admin), ShouldBeNil)

			So(f.cancelledReminders, ShouldResemble, []string{bookingID})
		})

		Convey("When dropping fails, the cancel fails with it", func() {
			f.reminderErr = testutil.ErrDBUnexpected

			So(f.svc.CancelBookingByUser(context.Background(), bookingID, userID), ShouldWrap, testutil.ErrDBUnexpected)
			So(f.svc.CancelBookingByAdmin(context.Background(), bookingID, admin), ShouldWrap, testutil.ErrDBUnexpected)
		})
	})
}
