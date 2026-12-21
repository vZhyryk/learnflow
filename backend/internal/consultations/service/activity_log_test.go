package consultationservice

import (
	"context"
	"testing"

	activitydomain "learnflow_backend/internal/activity/domain"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

func wantActivity(event activitydomain.EventType) activityCall {
	user := userID

	return activityCall{
		userID:       &user,
		eventType:    string(event),
		resourceType: string(activitydomain.ResourceTypeBooking),
		resourceID:   bookingID,
	}
}

func TestCreateBookingRecordsActivity(t *testing.T) {
	Convey("Given a free slot", t, func() {
		f := newBookingFixture()
		activity := &mockActivity{}
		f.svc.activityLog = activity

		Convey("When the booking is created, a create event is recorded for the client", func() {
			_, err := f.svc.CreateBooking(context.Background(), bookingRequest())

			So(err, ShouldBeNil)
			So(activity.calls, ShouldResemble, []activityCall{wantActivity(activitydomain.EventTypeCreate)})
		})

		Convey("When recording fails, the booking fails with the cause", func() {
			activity.err = testutil.ErrDBUnexpected

			_, err := f.svc.CreateBooking(context.Background(), bookingRequest())

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.CreateBooking: activity log")
		})

		Convey("When the booking is not created, nothing is recorded", func() {
			f.createBookErr = testutil.ErrDBUnexpected

			_, err := f.svc.CreateBooking(context.Background(), bookingRequest())

			So(err, ShouldNotBeNil)
			So(activity.calls, ShouldBeEmpty)
		})
	})
}

func TestCancelBookingByUserRecordsActivity(t *testing.T) {
	Convey("Given a booking the user cancels", t, func() {
		f := newActionFixture()
		activity := &mockActivity{}
		f.svc.activityLog = activity

		Convey("When it is cancelled, a cancel event is recorded for the client", func() {
			err := f.svc.CancelBookingByUser(context.Background(), bookingID, userID)

			So(err, ShouldBeNil)
			So(activity.calls, ShouldResemble, []activityCall{wantActivity(activitydomain.EventTypeCancel)})
		})

		Convey("When the cancel is refused, nothing is recorded", func() {
			f.getBookingErr = testutil.ErrDBUnexpected

			So(f.svc.CancelBookingByUser(context.Background(), bookingID, userID), ShouldNotBeNil)
			So(activity.calls, ShouldBeEmpty)
		})

		Convey("When recording fails, the cancel fails with the cause", func() {
			activity.err = testutil.ErrDBUnexpected

			err := f.svc.CancelBookingByUser(context.Background(), bookingID, userID)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.CancelBookingByUser: activity log")
		})
	})
}

func TestRescheduleBookingRecordsActivity(t *testing.T) {
	Convey("Given a booking the user moves to another slot", t, func() {
		f := newActionFixture()
		activity := &mockActivity{}
		f.svc.activityLog = activity
		req := consultationsdomain.RescheduleBookingRequest{BookingID: bookingID, UserID: userID, SlotID: slotB}

		Convey("When it is moved, an update event is recorded for the client", func() {
			So(f.svc.RescheduleBooking(context.Background(), req), ShouldBeNil)

			So(activity.calls, ShouldResemble, []activityCall{wantActivity(activitydomain.EventTypeUpdate)})
		})

		Convey("When recording fails, the reschedule fails with the cause", func() {
			activity.err = testutil.ErrDBUnexpected

			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.RescheduleBooking: activity log")
		})
	})
}

func TestFinishedBookingActivity(t *testing.T) {
	Convey("Given a booking whose consultation is over", t, func() {
		f := finishedFixture()
		activity := &mockActivity{}
		f.svc.activityLog = activity

		Convey("When it is completed, a complete event is recorded for the client", func() {
			So(f.svc.CompleteBooking(context.Background(), bookingID, admin), ShouldBeNil)

			So(activity.calls, ShouldResemble, []activityCall{wantActivity(activitydomain.EventTypeComplete)})
		})

		Convey("When recording the completion fails, it fails with the cause", func() {
			activity.err = testutil.ErrDBUnexpected

			err := f.svc.CompleteBooking(context.Background(), bookingID, admin)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.CompleteBooking: activity log")
		})

		Convey("When it is marked no-show, nothing is recorded", func() {
			So(f.svc.SetNoShowBooking(context.Background(), bookingID, admin), ShouldBeNil)

			So(activity.calls, ShouldBeEmpty)
		})
	})
}

func TestCancelBookingByAdminRecordsNoActivity(t *testing.T) {
	Convey("Given a booking the admin cancels", t, func() {
		f := newActionFixture()
		activity := &mockActivity{}
		f.svc.activityLog = activity

		Convey("When it is cancelled, nothing is recorded in the client's history", func() {
			So(f.svc.CancelBookingByAdmin(context.Background(), bookingID, admin), ShouldBeNil)

			So(activity.calls, ShouldBeEmpty)
		})
	})
}
