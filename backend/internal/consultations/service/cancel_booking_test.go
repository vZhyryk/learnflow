package consultationsservice

import (
	"context"
	"errors"
	"testing"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

func TestCancelBookingNotifiesTheOtherParty(t *testing.T) {
	Convey("Given a booking of Bob with consultant Anna", t, func() {
		f := newActionFixture()

		Convey("When the client cancels, only the consultant is told, keyed by the booking", func() {
			So(f.svc.CancelBookingByUser(context.Background(), bookingID, userID), ShouldBeNil)
			So(f.emits, ShouldHaveLength, 1)

			aggregate, eventType, toConsultant := emitted[events.BookingCancelPayload](f.emits[0])
			So(aggregate, ShouldEqual, bookingID)
			So(eventType, ShouldEqual, events.EventBookingAdminCancelled)
			So(toConsultant.BookingID, ShouldEqual, bookingID)
			So(toConsultant.Email, ShouldEqual, "anna@example.com")
			So(toConsultant.RecipientID, ShouldEqual, consultantID)
			So(toConsultant.ConsultantName, ShouldEqual, "Anna")
			So(toConsultant.ClientName, ShouldEqual, "Bob Kowalski")
			So(toConsultant.Start, ShouldEqual, f.oldSlot.Date.Format("2006-01-02")+" 09:00 (Europe/Warsaw)")
			So(toConsultant.Duration, ShouldEqual, "01:00")
		})

		Convey("When the consultant cancels, only the client is told", func() {
			So(f.svc.CancelBookingByAdmin(context.Background(), bookingID, admin), ShouldBeNil)
			So(f.emits, ShouldHaveLength, 1)

			_, eventType, toClient := emitted[events.BookingCancelPayload](f.emits[0])
			So(eventType, ShouldEqual, events.EventBookingUserCancelled)
			So(toClient.Email, ShouldEqual, "bob@example.com")
			So(toClient.RecipientID, ShouldEqual, userID)
			So(toClient.ClientName, ShouldEqual, "Bob")
			So(toClient.ConsultantName, ShouldEqual, "Anna Nowak")
		})

		Convey("A client without a last name gets no stray space in the consultant's email", func() {
			f.users[userID].LastName = ""

			So(f.svc.CancelBookingByUser(context.Background(), bookingID, userID), ShouldBeNil)

			_, _, toConsultant := emitted[events.BookingCancelPayload](f.emits[0])
			So(toConsultant.ClientName, ShouldEqual, "Bob")
		})
	})
}

func TestCancelBookingNotificationFailures(t *testing.T) {
	Convey("Given a booking to cancel", t, func() {
		f := newActionFixture()

		Convey("When the consultant's account cannot be found, the cancel fails and nothing is emitted", func() {
			delete(f.users, consultantID)

			err := f.svc.CancelBookingByUser(context.Background(), bookingID, userID)

			So(err, ShouldWrap, consultationsdomain.ErrUserNotFound)
			So(err.Error(), ShouldContainSubstring, "service.CancelBookingByUser")
			So(f.emits, ShouldBeEmpty)
		})

		Convey("When the client's account cannot be found, the admin cancel fails and is not audited", func() {
			delete(f.users, userID)

			err := f.svc.CancelBookingByAdmin(context.Background(), bookingID, admin)

			So(err, ShouldWrap, consultationsdomain.ErrUserNotFound)
			So(f.calls, ShouldNotContain, "audit")
		})

		Convey("When writing the event fails, the cancel fails and is not audited", func() {
			f.svc = newTestBookingServiceWithOutbox(f.repos, testutil.NewFailingOutbox(testutil.ErrDBUnexpected))

			err := f.svc.CancelBookingByAdmin(context.Background(), bookingID, admin)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.notifyCancelled")
			So(f.calls, ShouldNotContain, "audit")
		})

		Convey("When the booked slot is not booked any more, it is reported as broken data, not as a taken slot", func() {
			f.freeErr = consultationsdomain.ErrSlotNotAvailable

			err := f.svc.CancelBookingByUser(context.Background(), bookingID, userID)

			So(err, ShouldWrap, consultationsdomain.ErrBookedSlotNotBooked)
			So(errors.Is(err, consultationsdomain.ErrSlotNotAvailable), ShouldBeFalse)
			So(f.emits, ShouldBeEmpty)
		})
	})
}

func TestCancelBookingInactiveRecipient(t *testing.T) {
	Convey("Given a booking whose other party has an inactive account", t, func() {
		f := newActionFixture()

		Convey("A client cancel still goes through, without an email to the blocked consultant", func() {
			f.users[consultantID].Active = false

			So(f.svc.CancelBookingByUser(context.Background(), bookingID, userID), ShouldBeNil)
			So(f.calls, ShouldResemble, []string{"get_booking", "cancel_user", "free_slot"})
			So(f.emits, ShouldBeEmpty)
		})

		Convey("A consultant cancel still goes through and is audited, without an email to the deleted client", func() {
			f.users[userID].Active = false

			So(f.svc.CancelBookingByAdmin(context.Background(), bookingID, admin), ShouldBeNil)
			So(f.calls, ShouldContain, "audit")
			So(f.emits, ShouldBeEmpty)
		})
	})
}
