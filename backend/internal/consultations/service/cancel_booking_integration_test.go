//go:build integration

package consultationsservice

import (
	"context"
	"testing"

	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

// clearOutbox drops the booking's outbox rows written before the step under test, e.g. by CreateBooking.
func (f *bookedFixture) clearOutbox() {
	_, err := f.pool.Exec(context.Background(), `DELETE FROM event_outbox WHERE aggregate_type = 'booking' AND aggregate_id = $1`, f.bookingID)
	So(err, ShouldBeNil)
}

func TestCancelBookingOutbox_Integration(t *testing.T) {
	Convey("Given a committed booking whose client and consultant have profiles", t, func() {
		f := newBookedFixture(t)
		ctx := context.Background()
		f.withProfile(t, f.owner, "Bob", "Kowalski")
		f.withProfile(t, f.consultantID, "Anna", "Nowak")
		f.clearOutbox()

		Convey("A client cancel writes one notification, to the consultant, in the same transaction", func() {
			So(f.svc.CancelBookingByUser(ctx, f.bookingID, f.owner), ShouldBeNil)

			got := f.outboxPayloads(t)
			So(got, ShouldHaveLength, 1)
			toConsultant := got[events.EventBookingAdminCancelled]
			So(toConsultant, ShouldNotBeNil)
			So(toConsultant["booking_id"], ShouldEqual, f.bookingID)
			So(toConsultant["email"], ShouldEqual, f.email(t, f.consultantID))
			So(toConsultant["consultant_name"], ShouldEqual, "Anna")
			So(toConsultant["client_name"], ShouldEqual, "Bob Kowalski")
			So(toConsultant["start"], ShouldEqual, "2041-05-01 10:00 (Europe/Warsaw)")
			So(toConsultant["duration"], ShouldEqual, "02:00")
		})

		Convey("A consultant cancel writes one notification, to the client", func() {
			So(f.svc.CancelBookingByAdmin(ctx, f.bookingID, f.adminID), ShouldBeNil)

			got := f.outboxPayloads(t)
			So(got, ShouldHaveLength, 1)
			toClient := got[events.EventBookingUserCancelled]
			So(toClient, ShouldNotBeNil)
			So(toClient["email"], ShouldEqual, f.email(t, f.owner))
			So(toClient["client_name"], ShouldEqual, "Bob")
			So(toClient["consultant_name"], ShouldEqual, "Anna Nowak")
		})

		Convey("When the consultant is blocked, the client can still cancel, and no email is written", func() {
			_, err := f.pool.Exec(ctx, `UPDATE users SET status = 'blocked' WHERE id = $1`, f.consultantID)
			So(err, ShouldBeNil)
			t.Cleanup(func() {
				f.pool.Exec(context.Background(), `UPDATE users SET status = 'active' WHERE id = $1`, f.consultantID) //nolint:errcheck,gosec // best-effort cleanup
			})

			So(f.svc.CancelBookingByUser(ctx, f.bookingID, f.owner), ShouldBeNil)

			So(f.slotStatus(f.slotID), ShouldEqual, "available")
			status, _ := f.bookingState()
			So(status, ShouldEqual, "cancelled")
			So(f.outboxPayloads(t), ShouldBeEmpty)
		})

		Convey("When the client is soft-deleted, the consultant can still cancel, and no email is written", func() {
			_, err := f.pool.Exec(ctx, `UPDATE users SET deleted_at = now() WHERE id = $1`, f.owner)
			So(err, ShouldBeNil)

			So(f.svc.CancelBookingByAdmin(ctx, f.bookingID, f.adminID), ShouldBeNil)

			status, _ := f.bookingState()
			So(status, ShouldEqual, "cancelled")
			So(f.outboxPayloads(t), ShouldBeEmpty)
		})
	})
}

func TestCreateBookingOutbox_Integration(t *testing.T) {
	Convey("Given a client and a consultant with profiles and a free committed slot", t, func() {
		f := newBookedFixture(t)
		ctx := context.Background()
		client := f.newUser(t)
		f.withProfile(t, client, "Bob", "Kowalski")
		f.withProfile(t, f.consultantID, "Anna", "Nowak")
		slotID := testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, "2041-05-04", "09:00", "available")

		Convey("Booking it writes the consultant's and the client's notifications in the same transaction", func() {
			bookingID, err := f.svc.CreateBooking(ctx, bookingRequestFor(client, slotID))
			So(err, ShouldBeNil)

			booked := &bookedFixture{committedFixture: f.committedFixture, bookingID: bookingID}
			got := booked.outboxPayloads(t)
			So(got, ShouldHaveLength, 2)

			toConsultant := got[events.EventBookingAdminCreated]
			So(toConsultant, ShouldNotBeNil)
			So(toConsultant["email"], ShouldEqual, f.email(t, f.consultantID))
			So(toConsultant["client_name"], ShouldEqual, "Bob Kowalski")
			So(toConsultant["start"], ShouldEqual, "2041-05-04 09:00 (Europe/Warsaw)")
			So(toConsultant["goal_type"], ShouldEqual, "Analyze the situation")
			So(toConsultant["goal"], ShouldEqual, "understand what went wrong")

			toClient := got[events.EventBookingUserCreated]
			So(toClient, ShouldNotBeNil)
			So(toClient["email"], ShouldEqual, f.email(t, client))
			So(toClient["consultant_name"], ShouldEqual, "Anna Nowak")
			So(toClient["goal"], ShouldBeNil)
		})
	})
}
