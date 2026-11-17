package consultationsrepository

import (
	"context"
	"testing"
	"time"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

func uniqueViolation(constraint string) error {
	return &pgconn.PgError{Code: "23505", ConstraintName: constraint}
}

func TestCreateBookingUniqueViolation(t *testing.T) {
	Convey("Given a repository whose insert hits a unique index", t, func() {
		var scanErr error
		repo := newTestRepo(&testutil.MockQueryRunner{
			QueryRowFn: func(_ context.Context, _ string, _ ...any) pgx.Row {
				return &testutil.MockRow{ScanFn: func(...any) error { return scanErr }}
			},
		})

		Convey("When the slot already has a live booking, the slot is not available", func() {
			scanErr = uniqueViolation(bookingSlotUniqueIndex)

			got, err := repo.CreateBooking(context.Background(), fakeBooking())

			So(got, ShouldBeNil)
			So(err, ShouldEqual, consultationsdomain.ErrSlotNotAvailable)
		})

		Convey("When the brief already has a booking, the brief is used", func() {
			scanErr = uniqueViolation(bookingBriefUniqueIndex)

			got, err := repo.CreateBooking(context.Background(), fakeBooking())

			So(got, ShouldBeNil)
			So(err, ShouldEqual, consultationsdomain.ErrBriefIsUsed)
		})

		Convey("When another unique index is hit, the error is wrapped, not mapped", func() {
			scanErr = uniqueViolation("some_other_unique")

			_, err := repo.CreateBooking(context.Background(), fakeBooking())

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "repository.CreateBooking")
		})
	})
}

func TestUpdateBookingSlotUniqueViolation(t *testing.T) {
	Convey("Given a repository whose update hits a unique index", t, func() {
		var execErr error
		repo := newTestRepo(&testutil.MockQueryRunner{
			ExecFn: func(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
				return pgconn.CommandTag{}, execErr
			},
		})
		move := func() error {
			return repo.UpdateBookingSlot(context.Background(), "booking-1", "slot-2", time.Date(2031, 5, 1, 9, 0, 0, 0, time.UTC))
		}

		Convey("When the new slot already has a live booking, the slot is not available", func() {
			execErr = uniqueViolation(bookingSlotUniqueIndex)

			So(move(), ShouldEqual, consultationsdomain.ErrSlotNotAvailable)
		})

		Convey("When another unique index is hit, the error is wrapped, not mapped", func() {
			execErr = uniqueViolation("some_other_unique")

			err := move()

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "repository.UpdateBookingSlot")
		})
	})
}
