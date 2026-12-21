package consultationsservice

import (
	"context"
	"testing"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

func TestCreateBookingNotifications(t *testing.T) {
	Convey("Given Bob booking a free slot of consultant Anna", t, func() {
		f := newBookingFixture()

		Convey("The consultant gets the brief and the client a confirmation, both keyed by the booking", func() {
			_, err := f.svc.CreateBooking(context.Background(), bookingRequest())
			So(err, ShouldBeNil)
			So(f.emits, ShouldHaveLength, 2)

			aggregate, eventType, toConsultant := emitted[events.BookingCreatedPayload](f.emits[0])
			So(aggregate, ShouldEqual, bookingID)
			So(eventType, ShouldEqual, events.EventBookingAdminCreated)
			So(toConsultant.Email, ShouldEqual, "anna@example.com")
			So(toConsultant.RecipientID, ShouldEqual, consultantID)
			So(toConsultant.ConsultantName, ShouldEqual, "Anna")
			So(toConsultant.ClientName, ShouldEqual, "Bob Kowalski")
			So(toConsultant.Start, ShouldEqual, f.slot.Date.Format("2006-01-02")+" 10:00 (Europe/Warsaw)")
			So(toConsultant.Duration, ShouldEqual, "01:00")
			So(toConsultant.GoalType, ShouldEqual, "Analyze the situation")
			So(toConsultant.Goal, ShouldEqual, "understand what went wrong")

			_, eventType, toClient := emitted[events.BookingCreatedPayload](f.emits[1])
			So(eventType, ShouldEqual, events.EventBookingUserCreated)
			So(toClient.Email, ShouldEqual, "bob@example.com")
			So(toClient.RecipientID, ShouldEqual, userID)
			So(toClient.ClientName, ShouldEqual, "Bob")
			So(toClient.ConsultantName, ShouldEqual, "Anna Nowak")
			So(toClient.Goal, ShouldBeEmpty)
		})

		Convey("A slot of a blocked or missing consultant is not bookable: nothing is booked or emitted", func() {
			for _, breakConsultant := range []func(){
				func() { f.users[consultantID].Active = false },
				func() { delete(f.users, consultantID) },
			} {
				f.calls, f.emits = nil, nil
				breakConsultant()

				_, err := f.svc.CreateBooking(context.Background(), bookingRequest())

				So(err, ShouldWrap, consultationsdomain.ErrSlotNotAvailable)
				So(f.calls, ShouldResemble, []string{"get_slot"})
				So(f.emits, ShouldBeEmpty)
			}
		})

		Convey("When the client's account cannot be found for the confirmation, the booking fails", func() {
			delete(f.users, userID)

			_, err := f.svc.CreateBooking(context.Background(), bookingRequest())

			So(err, ShouldWrap, consultationsdomain.ErrUserNotFound)
			So(err.Error(), ShouldContainSubstring, "service.notifyCreated")
			So(f.emits, ShouldBeEmpty)
		})

		Convey("When the slot cannot be booked, nothing is emitted", func() {
			f.scheduleErr = consultationsdomain.ErrSlotNotAvailable

			_, err := f.svc.CreateBooking(context.Background(), bookingRequest())

			So(err, ShouldWrap, consultationsdomain.ErrSlotNotAvailable)
			So(f.emits, ShouldBeEmpty)
		})
	})
}

func TestCreateBookingEmitFailure(t *testing.T) {
	Convey("Given an outbox that cannot be written", t, func() {
		f := newBookingFixture()
		f.svc.outbox = testutil.NewFailingOutbox(testutil.ErrDBUnexpected)

		Convey("The booking fails with the outbox error and no id is returned for the rolled-back booking", func() {
			id, err := f.svc.CreateBooking(context.Background(), bookingRequest())

			So(id, ShouldBeEmpty)
			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.CreateBooking")
		})
	})
}
