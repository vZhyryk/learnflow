//go:build integration

package consultationsservice

import (
	"context"
	"errors"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"testing"

	. "github.com/smartystreets/goconvey/convey" //nolint:staticcheck
)

func TestSystemCancellation_Integration(t *testing.T) {
	Convey("Given a committed booking", t, func() {
		f := newBookedFixture(t)
		ctx := context.Background()

		cancelFor := func(userID string) error {
			return f.svc.transactor.InTransaction(ctx, func(ctx context.Context) error {
				return f.svc.CancelBookingsOfUser(ctx, userID)
			})
		}
		expectReleased := func() {
			status, _ := f.bookingState()
			So(status, ShouldEqual, "cancelled")
			So(f.slotStatus(f.slotID), ShouldEqual, "available")
		}

		Convey("Removing the client cancels it and frees the slot", func() {
			So(cancelFor(f.owner), ShouldBeNil)
			expectReleased()
		})

		Convey("Removing the consultant cancels it too", func() {
			So(cancelFor(f.consultantID), ShouldBeNil)
			expectReleased()
		})

		Convey("A recently made unconfirmed booking is kept", func() {
			So(f.svc.ExpireUnconfirmedBookings(ctx), ShouldBeNil)

			status, _ := f.bookingState()
			So(status, ShouldEqual, "created")
		})

		Convey("A booking nobody confirmed in time is released", func() {
			_, err := f.pool.Exec(ctx, `UPDATE consultation_bookings SET updated_at = now() - interval '49 hours' WHERE id = $1`, f.bookingID)
			So(err, ShouldBeNil)

			So(f.svc.ExpireUnconfirmedBookings(ctx), ShouldBeNil)
			expectReleased()
		})

		Convey("A past booking can be neither confirmed nor cancelled by the admin", func() {
			f.moveToPast()

			So(errors.Is(f.svc.ConfirmBooking(ctx, f.bookingID, f.adminID), consultationsdomain.ErrBookingInvalidState), ShouldBeTrue)
			So(errors.Is(f.svc.CancelBookingByAdmin(ctx, f.bookingID, f.adminID), consultationsdomain.ErrBookingInvalidState), ShouldBeTrue)
		})
	})
}
