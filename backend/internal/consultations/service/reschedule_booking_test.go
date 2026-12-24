package consultationsservice

import (
	"context"
	"encoding/json"
	"testing"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/events"

	. "github.com/smartystreets/goconvey/convey"
)

const (
	consultantID     = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	prevConsultantID = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
)

// emitted decodes one recorded outbox Exec call: (aggregateType, aggregateID, eventType, payloadJSON).
func emitted[T any](call []any) (aggregateID string, eventType events.EventType, payload T) {
	aggregateID, okID := call[1].(string)
	rawType, okType := call[2].(string)
	data, okData := call[3].(string)
	if !okID || !okType || !okData {
		panic("emitted: unexpected outbox Exec args")
	}
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		panic("emitted: unmarshal payload: " + err.Error())
	}

	return aggregateID, events.EventType(rawType), payload
}

func TestRescheduleBookingNotifications(t *testing.T) {
	Convey("Given a booking moved to another slot of the same consultant", t, func() {
		f := newActionFixture()
		req := consultationsdomain.RescheduleBookingRequest{BookingID: bookingID, UserID: userID, SlotID: slotB}

		Convey("The consultant and the client are notified, keyed by the booking", func() {
			So(f.svc.RescheduleBooking(context.Background(), req), ShouldBeNil)
			So(f.emits, ShouldHaveLength, 2)

			aggregate, eventType, toConsultant := emitted[events.BookingRescheduleAdminPayload](f.emits[0])
			So(aggregate, ShouldEqual, bookingID)
			So(eventType, ShouldEqual, events.EventBookingAdminRescheduled)
			So(toConsultant.BookingID, ShouldEqual, bookingID)
			So(toConsultant.Email, ShouldEqual, "anna@example.com")
			So(toConsultant.RecipientID, ShouldEqual, consultantID)
			So(toConsultant.ConsultantName, ShouldEqual, "Anna")
			So(toConsultant.ClientName, ShouldEqual, "Bob Kowalski")

			aggregate, eventType, toClient := emitted[events.BookingRescheduleUserPayload](f.emits[1])
			So(aggregate, ShouldEqual, bookingID)
			So(eventType, ShouldEqual, events.EventBookingUserRescheduled)
			So(toClient.Email, ShouldEqual, "bob@example.com")
			So(toClient.RecipientID, ShouldEqual, userID)
			So(toClient.ClientName, ShouldEqual, "Bob")
			So(toClient.ConsultantName, ShouldEqual, "Anna Nowak")
		})

		Convey("Times carry the schedule time zone and the duration is hours:minutes", func() {
			So(f.svc.RescheduleBooking(context.Background(), req), ShouldBeNil)

			_, _, toClient := emitted[events.BookingRescheduleUserPayload](f.emits[1])
			So(toClient.OldStart, ShouldEqual, f.oldSlot.Date.Format("2006-01-02")+" 09:00 (Europe/Warsaw)")
			So(toClient.NewStart, ShouldEqual, f.slot.Date.Format("2006-01-02")+" 10:00 (Europe/Warsaw)")
			So(toClient.Duration, ShouldEqual, "01:00")
		})

		Convey("When the new slot's consultant account is gone, the slot is not bookable and nothing changes", func() {
			delete(f.users, consultantID)
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrSlotNotAvailable)
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot"})
			So(f.emits, ShouldBeEmpty)
		})
	})
}

func TestRescheduleBookingConsultantChanged(t *testing.T) {
	Convey("Given a booking moved to a slot of another consultant", t, func() {
		f := newActionFixture()
		f.oldSlot.ConsultantID = prevConsultantID
		req := consultationsdomain.RescheduleBookingRequest{BookingID: bookingID, UserID: userID, SlotID: slotB}

		Convey("The previous consultant is told the slot is free, between the other two notifications", func() {
			So(f.svc.RescheduleBooking(context.Background(), req), ShouldBeNil)
			So(f.emits, ShouldHaveLength, 3)

			aggregate, eventType, toPrevious := emitted[events.BookingRescheduleChangedPayload](f.emits[1])
			So(aggregate, ShouldEqual, bookingID)
			So(eventType, ShouldEqual, events.EventBookingChangedRescheduled)
			So(toPrevious.Email, ShouldEqual, "ola@example.com")
			So(toPrevious.RecipientID, ShouldEqual, prevConsultantID)
			So(toPrevious.ConsultantName, ShouldEqual, "Ola")
			So(toPrevious.ClientName, ShouldEqual, "Bob Kowalski")

			_, lastType, _ := emitted[events.BookingRescheduleUserPayload](f.emits[2])
			So(lastType, ShouldEqual, events.EventBookingUserRescheduled)
		})

		Convey("When the previous consultant's account is gone, the move is refused", func() {
			delete(f.users, prevConsultantID)

			So(f.svc.RescheduleBooking(context.Background(), req), ShouldWrap, consultationsdomain.ErrUserNotFound)
		})
	})
}

func TestRescheduleBookingInactiveRecipient(t *testing.T) {
	Convey("Given a booking moved while some party's account is inactive", t, func() {
		f := newActionFixture()
		req := consultationsdomain.RescheduleBookingRequest{BookingID: bookingID, UserID: userID, SlotID: slotB}

		Convey("A slot of a blocked new consultant is not bookable: the move is refused and nothing changes", func() {
			f.users[consultantID].Active = false

			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrSlotNotAvailable)
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot"})
			So(f.emits, ShouldBeEmpty)
		})

		Convey("An inactive previous consultant is not told the slot is free", func() {
			f.oldSlot.ConsultantID = prevConsultantID
			f.users[prevConsultantID].Active = false

			So(f.svc.RescheduleBooking(context.Background(), req), ShouldBeNil)
			So(f.emits, ShouldHaveLength, 2)
			for _, call := range f.emits {
				_, eventType, _ := emitted[map[string]any](call)
				So(eventType, ShouldNotEqual, events.EventBookingChangedRescheduled)
			}
		})
	})
}
