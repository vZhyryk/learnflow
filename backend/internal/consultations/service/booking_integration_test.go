//go:build integration

package consultationsservice

import (
	"context"
	"errors"
	activityrepository "learnflow_backend/internal/activity/repository"
	"testing"
	"time"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	consultationsrepository "learnflow_backend/internal/consultations/repository"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/repository"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

// unknownUUID is a well-formed id that matches no row.
const unknownUUID = "00000000-0000-4000-8000-000000000000"

func newIntegrationService(tx pgx.Tx) *Service {
	repo := &consultationsrepository.Repository{BaseRepository: repository.BaseRepository{DB: tx}}

	activity := &activityrepository.Repository{BaseRepository: repository.BaseRepository{DB: tx}}

	return New(Repos{SlotRepo: repo, BriefRepo: repo, BookingRepo: repo, ActionRepo: &mockActionRepo{}, ActivityLog: activity},
		testutil.NoopTransactor{}, testSchedule(), events.NewOutboxWriterWithRunner(tx))
}

func TestCreateBooking_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a booking service backed by real Postgres", t, func() {
		Convey("A free slot is booked together with its brief and booking", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				svc := newIntegrationService(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				slotID := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2041-05-01", "10:00", "available")

				id, err := svc.CreateBooking(ctx, bookingRequestFor(userID, slotID))

				So(err, ShouldBeNil)
				So(id, ShouldNotBeEmpty)

				var slotStatus string
				var slotUpdatedBy *string
				So(tx.QueryRow(ctx, `SELECT status, updated_by FROM consultation_slots WHERE id = $1`, slotID).Scan(&slotStatus, &slotUpdatedBy), ShouldBeNil)
				So(slotStatus, ShouldEqual, "booked")
				So(slotUpdatedBy, ShouldNotBeNil)
				So(*slotUpdatedBy, ShouldEqual, userID)

				var status, briefID, bookingSlot, bookingUser string
				var scheduledAt time.Time
				So(tx.QueryRow(ctx, `SELECT status, brief_id, slot_id, user_id, scheduled_at FROM consultation_bookings WHERE id = $1`, id).
					Scan(&status, &briefID, &bookingSlot, &bookingUser, &scheduledAt), ShouldBeNil)
				So(status, ShouldEqual, "created")
				So(bookingSlot, ShouldEqual, slotID)
				So(bookingUser, ShouldEqual, userID)
				So(scheduledAt.Equal(time.Date(2041, 5, 1, 10, 0, 0, 0, svc.schedule.Location)), ShouldBeTrue)

				var goal string
				So(tx.QueryRow(ctx, `SELECT goal FROM consultation_briefs WHERE id = $1`, briefID).Scan(&goal), ShouldBeNil)
				So(goal, ShouldEqual, "understand what went wrong")
			})
		})

		Convey("A second client cannot book the same slot, and nothing extra is stored", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				svc := newIntegrationService(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				first := testutil.InsertRandomTestUser(t, tx)
				second := testutil.InsertRandomTestUser(t, tx)
				slotID := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2041-05-01", "10:00", "available")

				_, err := svc.CreateBooking(ctx, bookingRequestFor(first, slotID))
				So(err, ShouldBeNil)

				_, err = svc.CreateBooking(ctx, bookingRequestFor(second, slotID))

				So(errors.Is(err, consultationsdomain.ErrSlotNotAvailable), ShouldBeTrue)
				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM consultation_briefs WHERE slot_id = $1`, slotID), ShouldEqual, 1)
				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM consultation_bookings WHERE slot_id = $1`, slotID), ShouldEqual, 1)
			})
		})
	})
}

func TestCreateBookingRefused_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a booking service backed by real Postgres", t, func() {
		Convey("A blocked or past slot is refused and nothing is stored", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				svc := newIntegrationService(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				blocked := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2041-05-01", "10:00", "blocked")
				past := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2020-01-01", "10:00", "available")

				_, err := svc.CreateBooking(ctx, bookingRequestFor(userID, blocked))
				So(errors.Is(err, consultationsdomain.ErrSlotNotAvailable), ShouldBeTrue)

				_, err = svc.CreateBooking(ctx, bookingRequestFor(userID, past))
				So(errors.Is(err, consultationsdomain.ErrSlotNotAvailable), ShouldBeTrue)

				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM consultation_briefs WHERE user_id = $1`, userID), ShouldEqual, 0)
				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM consultation_bookings WHERE user_id = $1`, userID), ShouldEqual, 0)
			})
		})

		Convey("A free slot of a blocked or soft-deleted consultant is refused and stays available", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				svc := newIntegrationService(tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				blocked := testutil.InsertRandomTestUser(t, tx)
				deleted := testutil.InsertRandomTestUser(t, tx)
				_, err := tx.Exec(ctx, `UPDATE users SET status = 'blocked' WHERE id = $1`, blocked)
				So(err, ShouldBeNil)
				_, err = tx.Exec(ctx, `UPDATE users SET deleted_at = now() WHERE id = $1`, deleted)
				So(err, ShouldBeNil)

				for _, consultantID := range []string{blocked, deleted} {
					slotID := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2041-05-01", "10:00", "available")

					_, err = svc.CreateBooking(ctx, bookingRequestFor(userID, slotID))

					So(errors.Is(err, consultationsdomain.ErrSlotNotAvailable), ShouldBeTrue)
					So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM consultation_slots WHERE id = $1 AND status = 'available'`, slotID), ShouldEqual, 1)
				}
				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM consultation_bookings WHERE user_id = $1`, userID), ShouldEqual, 0)
			})
		})

		Convey("An unknown slot gives ErrSlotNotFound", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				svc := newIntegrationService(tx)
				userID := testutil.InsertRandomTestUser(t, tx)

				_, err := svc.CreateBooking(ctx, bookingRequestFor(userID, unknownUUID))

				So(errors.Is(err, consultationsdomain.ErrSlotNotFound), ShouldBeTrue)
			})
		})
	})
}
