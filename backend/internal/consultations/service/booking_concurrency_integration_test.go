//go:build integration

package consultationsservice

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	auditdomain "learnflow_backend/internal/audit/domain"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

const (
	deadlockCode   = "40P01"
	raceIterations = 5
)

func isDeadlock(err error) bool {
	var pgErr *pgconn.PgError

	return errors.As(err, &pgErr) && pgErr.Code == deadlockCode
}

// runTogether starts every fn at the same moment and returns their errors in order.
func runTogether(fns ...func() error) []error {
	errs := make([]error, len(fns))
	start := make(chan struct{})
	var wg sync.WaitGroup

	for i, fn := range fns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = fn()
		}()
	}

	close(start)
	wg.Wait()

	return errs
}

func assertAllFailuresAre(errs []error, target error) {
	for _, err := range errs {
		if err != nil {
			So(errors.Is(err, target), ShouldBeTrue)
		}
	}
}

func assertNoDeadlock(errs []error) {
	for _, err := range errs {
		So(isDeadlock(err), ShouldBeFalse)
	}
}

func countSuccesses(errs []error) int {
	won := 0
	for _, err := range errs {
		if err == nil {
			won++
		}
	}

	return won
}

func (f *committedFixture) freeSlot(t *testing.T, iteration int, start string) string {
	return testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, fmt.Sprintf("2041-06-%02d", iteration+1), start, "available")
}

func (f *committedFixture) bookNew(t *testing.T, slotID string) (owner, bookingID string) {
	owner = f.newUser(t)
	bookingID, err := f.svc.CreateBooking(context.Background(), bookingRequestFor(owner, slotID))
	So(err, ShouldBeNil)

	return owner, bookingID
}

func (f *committedFixture) bookingRow(bookingID string) (status, slotID string) {
	So(f.pool.QueryRow(context.Background(), `SELECT status, slot_id FROM consultation_bookings WHERE id = $1`, bookingID).Scan(&status, &slotID), ShouldBeNil)

	return status, slotID
}

func (f *committedFixture) briefOf(bookingID string) string {
	var briefID string
	So(f.pool.QueryRow(context.Background(), `SELECT brief_id FROM consultation_bookings WHERE id = $1`, bookingID).Scan(&briefID), ShouldBeNil)

	return briefID
}

func TestRescheduleToSameSlotConcurrency_Integration(t *testing.T) {
	Convey("Given committed bookings and a real transactor", t, func() {
		f := newCommittedFixture(t)
		ctx := context.Background()

		Convey("Two bookings moving to the same free slot: exactly one wins and the loser keeps its slot", func() {
			for i := range raceIterations {
				firstSlot, secondSlot, target := f.freeSlot(t, i, "09:00"), f.freeSlot(t, i, "10:00"), f.freeSlot(t, i, "11:00")
				firstOwner, firstBooking := f.bookNew(t, firstSlot)
				secondOwner, secondBooking := f.bookNew(t, secondSlot)

				errs := runTogether(
					func() error {
						return f.svc.RescheduleBooking(ctx, consultationsdomain.RescheduleBookingRequest{BookingID: firstBooking, UserID: firstOwner, SlotID: target})
					},
					func() error {
						return f.svc.RescheduleBooking(ctx, consultationsdomain.RescheduleBookingRequest{BookingID: secondBooking, UserID: secondOwner, SlotID: target})
					},
				)

				So(countSuccesses(errs), ShouldEqual, 1)
				assertAllFailuresAre(errs, consultationsdomain.ErrSlotNotAvailable)
				So(f.slotStatus(target), ShouldEqual, "booked")
				So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM consultation_bookings WHERE slot_id = $1`, target), ShouldEqual, 1)
				So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM consultation_slots WHERE id = ANY($1) AND status = 'booked'`, []string{firstSlot, secondSlot, target}), ShouldEqual, 2)
			}
		})
	})
}

func TestRescheduleSwapConcurrency_Integration(t *testing.T) {
	Convey("Given committed bookings and a real transactor", t, func() {
		f := newCommittedFixture(t)
		ctx := context.Background()

		// A swap is refused before any slot is locked (the target is booked); lock ordering is covered by the bulk update test below.
		Convey("Two users cannot take each other's booked slot", func() {
			for i := range raceIterations {
				slotX, slotY := f.freeSlot(t, i, "09:00"), f.freeSlot(t, i, "10:00")
				ownerA, bookingA := f.bookNew(t, slotX)
				ownerB, bookingB := f.bookNew(t, slotY)

				errs := runTogether(
					func() error {
						return f.svc.RescheduleBooking(ctx, consultationsdomain.RescheduleBookingRequest{BookingID: bookingA, UserID: ownerA, SlotID: slotY})
					},
					func() error {
						return f.svc.RescheduleBooking(ctx, consultationsdomain.RescheduleBookingRequest{BookingID: bookingB, UserID: ownerB, SlotID: slotX})
					},
				)

				for _, err := range errs {
					So(isDeadlock(err), ShouldBeFalse)
					So(errors.Is(err, consultationsdomain.ErrSlotNotAvailable), ShouldBeTrue)
				}
				_, slotOfA := f.bookingRow(bookingA)
				_, slotOfB := f.bookingRow(bookingB)
				So(slotOfA, ShouldEqual, slotX)
				So(slotOfB, ShouldEqual, slotY)
				So(f.slotStatus(slotX), ShouldEqual, "booked")
				So(f.slotStatus(slotY), ShouldEqual, "booked")
			}
		})
	})
}

func TestRescheduleVsCancelConcurrency_Integration(t *testing.T) {
	Convey("Given committed bookings and a real transactor", t, func() {
		f := newCommittedFixture(t)
		ctx := context.Background()

		Convey("Rescheduling while the same booking is cancelled leaves the slots consistent", func() {
			for i := range raceIterations {
				oldSlot, newSlot := f.freeSlot(t, i, "09:00"), f.freeSlot(t, i, "10:00")
				owner, bookingID := f.bookNew(t, oldSlot)

				errs := runTogether(
					func() error {
						return f.svc.RescheduleBooking(ctx, consultationsdomain.RescheduleBookingRequest{BookingID: bookingID, UserID: owner, SlotID: newSlot})
					},
					func() error { return f.svc.CancelBookingByUser(ctx, bookingID, owner) },
				)

				assertNoDeadlock(errs)
				So(errs[1], ShouldBeNil)
				status, current := f.bookingRow(bookingID)
				So(status, ShouldEqual, "cancelled")
				So(f.slotStatus(current), ShouldEqual, "available")
				So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM consultation_slots WHERE id = ANY($1) AND status = 'booked'`, []string{oldSlot, newSlot}), ShouldEqual, 0)
			}
		})
	})
}

func TestCancelConcurrency_Integration(t *testing.T) {
	Convey("Given a committed booking and a real transactor", t, func() {
		f := newBookedFixture(t)
		ctx := context.Background()

		Convey("Of several simultaneous cancellations by the owner, exactly one wins and the slot is freed once", func() {
			errs := runTogether(
				func() error { return f.svc.CancelBookingByUser(ctx, f.bookingID, f.owner) },
				func() error { return f.svc.CancelBookingByUser(ctx, f.bookingID, f.owner) },
				func() error { return f.svc.CancelBookingByUser(ctx, f.bookingID, f.owner) },
			)

			So(countSuccesses(errs), ShouldEqual, 1)
			assertAllFailuresAre(errs, consultationsdomain.ErrBookingInvalidState)
			So(f.slotStatus(f.slotID), ShouldEqual, "available")
		})
	})
}

func TestConfirmConcurrency_Integration(t *testing.T) {
	Convey("Given a committed booking and a real transactor", t, func() {
		f := newBookedFixture(t)
		ctx := context.Background()

		Convey("Of several simultaneous confirmations, exactly one wins and is audited once", func() {
			errs := runTogether(
				func() error { return f.svc.ConfirmBooking(ctx, f.bookingID, f.adminID) },
				func() error { return f.svc.ConfirmBooking(ctx, f.bookingID, f.adminID) },
				func() error { return f.svc.ConfirmBooking(ctx, f.bookingID, f.adminID) },
			)

			So(countSuccesses(errs), ShouldEqual, 1)
			assertAllFailuresAre(errs, consultationsdomain.ErrBookingInvalidState)
			status, _ := f.bookingState()
			So(status, ShouldEqual, "confirmed")
			So(f.auditCount(t, auditdomain.ActionConfirmBooking), ShouldEqual, 1)
		})
	})
}

func TestConfirmVsCancelConcurrency_Integration(t *testing.T) {
	Convey("Given a committed booking and a real transactor", t, func() {
		f := newBookedFixture(t)
		ctx := context.Background()

		Convey("A confirmation racing the owner's cancellation ends in one consistent state", func() {
			errs := runTogether(
				func() error { return f.svc.ConfirmBooking(ctx, f.bookingID, f.adminID) },
				func() error { return f.svc.CancelBookingByUser(ctx, f.bookingID, f.owner) },
			)

			assertNoDeadlock(errs)
			status, _ := f.bookingState()
			So(status == "confirmed" || status == "cancelled", ShouldBeTrue)
			if status == "cancelled" {
				So(f.slotStatus(f.slotID), ShouldEqual, "available")
			} else {
				So(f.slotStatus(f.slotID), ShouldEqual, "booked")
			}
		})
	})
}

func TestBriefUpdateConcurrency_Integration(t *testing.T) {
	Convey("Given committed bookings and a real transactor", t, func() {
		f := newCommittedFixture(t)
		ctx := context.Background()

		Convey("Updating a brief while its booking is rescheduled neither deadlocks nor loses the update", func() {
			for i := range raceIterations {
				oldSlot, newSlot := f.freeSlot(t, i, "09:00"), f.freeSlot(t, i, "10:00")
				owner, bookingID := f.bookNew(t, oldSlot)
				briefID := f.briefOf(bookingID)
				update := consultationsdomain.UpdateBriefContextRequest{
					BriefID: briefID, UserID: owner, GoalType: consultationsdomain.CheckPartnerBriefGoal,
					Goal: "check my partner honestly", Context: fmt.Sprintf("%0500d", i),
				}

				errs := runTogether(
					func() error { return f.svc.UpdateContextBrief(ctx, update) },
					func() error {
						return f.svc.RescheduleBooking(ctx, consultationsdomain.RescheduleBookingRequest{BookingID: bookingID, UserID: owner, SlotID: newSlot})
					},
				)

				for _, err := range errs {
					So(isDeadlock(err), ShouldBeFalse)
					So(err, ShouldBeNil)
				}
				var goalType, text, slotID string
				So(f.pool.QueryRow(ctx, `SELECT goal_type, context, slot_id FROM consultation_briefs WHERE id = $1`, briefID).Scan(&goalType, &text, &slotID), ShouldBeNil)
				So(goalType, ShouldEqual, "check_partner")
				So(text, ShouldEqual, update.Context)
				So(slotID, ShouldEqual, newSlot)
			}
		})
	})
}

func TestRescheduleVsSlotUpdateConcurrency_Integration(t *testing.T) {
	Convey("Given committed bookings and a real transactor", t, func() {
		f := newCommittedFixture(t)
		ctx := context.Background()

		Convey("An admin blocking both slots while the booking moves between them never deadlocks", func() {
			for i := range raceIterations {
				oldSlot, newSlot := f.freeSlot(t, i, "09:00"), f.freeSlot(t, i, "10:00")
				owner, bookingID := f.bookNew(t, oldSlot)

				errs := runTogether(
					func() error {
						return f.svc.RescheduleBooking(ctx, consultationsdomain.RescheduleBookingRequest{BookingID: bookingID, UserID: owner, SlotID: newSlot})
					},
					func() error {
						_, err := f.svc.UpdateSlots(ctx, consultationsdomain.UpdateSlotsRequest{AdminUserID: f.consultantID, Slots: []consultationsdomain.SlotStatusChange{
							{SlotID: newSlot, Status: consultationsdomain.SlotStatusBlocked},
							{SlotID: oldSlot, Status: consultationsdomain.SlotStatusBlocked},
						}})
						return err
					},
				)

				assertNoDeadlock(errs)
				So(errs[1], ShouldBeNil)
				if errs[0] != nil {
					So(errors.Is(errs[0], consultationsdomain.ErrSlotNotAvailable), ShouldBeTrue)
					So(f.slotStatus(oldSlot), ShouldEqual, "booked")
					So(f.slotStatus(newSlot), ShouldEqual, "blocked")
				} else {
					So(f.slotStatus(newSlot), ShouldEqual, "booked")
				}
			}
		})
	})
}
