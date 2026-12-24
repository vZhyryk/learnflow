//go:build integration

package consultationsservice

import (
	"context"
	"errors"
	"testing"
	"time"

	auditdomain "learnflow_backend/internal/audit/domain"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

// bookedFixture is a committed booking on a free slot, ready for the flows that follow a booking.
type bookedFixture struct {
	*committedFixture
	owner     string
	slotID    string
	bookingID string
}

func newBookedFixture(t *testing.T) *bookedFixture {
	f := newCommittedFixture(t)
	owner := f.newUser(t)
	slotID := testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, "2041-05-01", "10:00", "available")
	bookingID, err := f.svc.CreateBooking(context.Background(), bookingRequestFor(owner, slotID))
	So(err, ShouldBeNil)

	return &bookedFixture{committedFixture: f, owner: owner, slotID: slotID, bookingID: bookingID}
}

func (f *bookedFixture) bookingState() (status string, handledBy *string) {
	So(f.pool.QueryRow(context.Background(), `SELECT status, handled_by_user_id FROM consultation_bookings WHERE id = $1`, f.bookingID).Scan(&status, &handledBy), ShouldBeNil)

	return status, handledBy
}

func (f *bookedFixture) moveToPast() {
	_, err := f.pool.Exec(context.Background(), `UPDATE consultation_bookings SET scheduled_at = now() - interval '1 day' WHERE id = $1`, f.bookingID)
	So(err, ShouldBeNil)
}

func (f *bookedFixture) auditCount(t *testing.T, action auditdomain.AdminActionType) int {
	return testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM admin_actions WHERE target_id = $1 AND action_type = $2`, f.bookingID, string(action))
}

func TestRescheduleBooking_Integration(t *testing.T) {
	Convey("Given a committed booking and a real transactor", t, func() {
		f := newBookedFixture(t)
		ctx := context.Background()
		newSlot := testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, "2041-05-02", "12:00", "available")
		req := consultationsdomain.RescheduleBookingRequest{BookingID: f.bookingID, UserID: f.owner, SlotID: newSlot}

		Convey("The same booking and brief move to the new slot, and the old slot is freed", func() {
			So(f.svc.RescheduleBooking(ctx, req), ShouldBeNil)

			So(f.slotStatus(f.slotID), ShouldEqual, "available")
			So(f.slotStatus(newSlot), ShouldEqual, "booked")

			var slotID string
			var scheduledAt time.Time
			So(f.pool.QueryRow(ctx, `SELECT slot_id, scheduled_at FROM consultation_bookings WHERE id = $1`, f.bookingID).Scan(&slotID, &scheduledAt), ShouldBeNil)
			So(slotID, ShouldEqual, newSlot)
			So(scheduledAt.Equal(time.Date(2041, 5, 2, 12, 0, 0, 0, f.svc.schedule.Location)), ShouldBeTrue)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM consultation_briefs b JOIN consultation_bookings k ON k.brief_id = b.id WHERE k.id = $1 AND b.slot_id = $2`, f.bookingID, newSlot), ShouldEqual, 1)
		})

		Convey("A taken target slot rolls everything back, the old slot stays booked", func() {
			taken := testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, "2041-05-03", "12:00", "booked")
			req.SlotID = taken

			err := f.svc.RescheduleBooking(ctx, req)

			So(errors.Is(err, consultationsdomain.ErrSlotNotAvailable), ShouldBeTrue)
			So(f.slotStatus(f.slotID), ShouldEqual, "booked")
			var slotID string
			So(f.pool.QueryRow(ctx, `SELECT slot_id FROM consultation_bookings WHERE id = $1`, f.bookingID).Scan(&slotID), ShouldBeNil)
			So(slotID, ShouldEqual, f.slotID)
		})

		Convey("Another user cannot move the booking", func() {
			req.UserID = f.newUser(t)

			So(errors.Is(f.svc.RescheduleBooking(ctx, req), consultationsdomain.ErrBookingNotFound), ShouldBeTrue)
			So(f.slotStatus(f.slotID), ShouldEqual, "booked")
		})

		Convey("Moving to the current slot is refused", func() {
			req.SlotID = f.slotID

			So(errors.Is(f.svc.RescheduleBooking(ctx, req), consultationsdomain.ErrSameSlot), ShouldBeTrue)
		})

		Convey("A confirmed booking moved to another consultant's slot returns to created and belongs to the new consultant", func() {
			So(f.svc.ConfirmBooking(ctx, f.bookingID, f.adminID), ShouldBeNil)
			otherConsultant := f.newUser(t)
			req.SlotID = testutil.InsertTestConsultationSlot(t, f.pool, otherConsultant, "2041-05-03", "12:00", "available")

			So(f.svc.RescheduleBooking(ctx, req), ShouldBeNil)

			status, handledBy := f.bookingState()
			So(status, ShouldEqual, "created")
			So(handledBy, ShouldBeNil)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM consultation_bookings WHERE id = $1 AND confirmed_at IS NULL`, f.bookingID), ShouldEqual, 1)
			So(errors.Is(f.svc.ConfirmBooking(ctx, f.bookingID, f.adminID), consultationsdomain.ErrBookingNotFound), ShouldBeTrue)
			So(f.svc.ConfirmBooking(ctx, f.bookingID, otherConsultant), ShouldBeNil)
		})

		Convey("A booking that starts within 48 hours cannot be moved", func() {
			soon := time.Now().Add(consultationsdomain.RescheduleMinNotice / 2)
			_, err := f.pool.Exec(ctx, `UPDATE consultation_bookings SET scheduled_at = $2 WHERE id = $1`, f.bookingID, soon)
			So(err, ShouldBeNil)

			So(errors.Is(f.svc.RescheduleBooking(ctx, req), consultationsdomain.ErrRescheduleTooLate), ShouldBeTrue)
			So(f.slotStatus(newSlot), ShouldEqual, "available")
		})
	})
}

func TestCancelBooking_Integration(t *testing.T) {
	Convey("Given a committed booking and a real transactor", t, func() {
		f := newBookedFixture(t)
		ctx := context.Background()
		other := f.newUser(t)

		Convey("The user's cancellation frees the slot and writes no admin action", func() {
			So(f.svc.CancelBookingByUser(ctx, f.bookingID, f.owner), ShouldBeNil)

			status, _ := f.bookingState()
			So(status, ShouldEqual, "cancelled")
			So(f.slotStatus(f.slotID), ShouldEqual, "available")
			So(f.auditCount(t, auditdomain.ActionCancelBooking), ShouldEqual, 0)
		})

		Convey("Another user cannot cancel the booking", func() {
			So(errors.Is(f.svc.CancelBookingByUser(ctx, f.bookingID, other), consultationsdomain.ErrBookingNotFound), ShouldBeTrue)

			status, _ := f.bookingState()
			So(status, ShouldEqual, "created")
			So(f.slotStatus(f.slotID), ShouldEqual, "booked")
		})

		Convey("The consultant of the slot cancels a booking nobody has confirmed, freeing the slot and auditing it", func() {
			So(f.svc.CancelBookingByAdmin(ctx, f.bookingID, f.adminID), ShouldBeNil)

			status, handledBy := f.bookingState()
			So(status, ShouldEqual, "cancelled")
			So(handledBy, ShouldNotBeNil)
			So(*handledBy, ShouldEqual, f.adminID)
			So(f.slotStatus(f.slotID), ShouldEqual, "available")
			So(f.auditCount(t, auditdomain.ActionCancelBooking), ShouldEqual, 1)
		})

		Convey("A confirmed booking is cancelled by the consultant, and an admin of another slot sees it as not found", func() {
			So(f.svc.ConfirmBooking(ctx, f.bookingID, f.adminID), ShouldBeNil)

			err := f.svc.CancelBookingByAdmin(ctx, f.bookingID, other)
			So(errors.Is(err, consultationsdomain.ErrBookingNotFound), ShouldBeTrue)
			status, _ := f.bookingState()
			So(status, ShouldEqual, "confirmed")
			So(f.slotStatus(f.slotID), ShouldEqual, "booked")
			So(f.auditCount(t, auditdomain.ActionCancelBooking), ShouldEqual, 0)

			So(f.svc.CancelBookingByAdmin(ctx, f.bookingID, f.adminID), ShouldBeNil)
			So(f.slotStatus(f.slotID), ShouldEqual, "available")
		})

		Convey("A cancelled booking cannot be cancelled again", func() {
			So(f.svc.CancelBookingByUser(ctx, f.bookingID, f.owner), ShouldBeNil)

			So(errors.Is(f.svc.CancelBookingByAdmin(ctx, f.bookingID, f.adminID), consultationsdomain.ErrBookingInvalidState), ShouldBeTrue)
			So(errors.Is(f.svc.CancelBookingByUser(ctx, f.bookingID, f.owner), consultationsdomain.ErrBookingInvalidState), ShouldBeTrue)
		})
	})
}

func TestConfirmAndComplete_Flow_Integration(t *testing.T) {
	Convey("Given a committed booking and a real transactor", t, func() {
		f := newBookedFixture(t)
		ctx := context.Background()

		Convey("Confirming records the admin and audits it; confirming twice fails", func() {
			So(f.svc.ConfirmBooking(ctx, f.bookingID, f.adminID), ShouldBeNil)

			status, handledBy := f.bookingState()
			So(status, ShouldEqual, "confirmed")
			So(handledBy, ShouldNotBeNil)
			So(*handledBy, ShouldEqual, f.adminID)
			So(f.auditCount(t, auditdomain.ActionConfirmBooking), ShouldEqual, 1)
			So(errors.Is(f.svc.ConfirmBooking(ctx, f.bookingID, f.adminID), consultationsdomain.ErrBookingInvalidState), ShouldBeTrue)
			So(f.auditCount(t, auditdomain.ActionConfirmBooking), ShouldEqual, 1)
		})

		Convey("Only a confirmed booking is completed, and only by the consultant of its slot", func() {
			// Confirmation is only possible ahead of the start, so the unconfirmed case is checked first.
			f.moveToPast()
			So(errors.Is(f.svc.CompleteBooking(ctx, f.bookingID, f.adminID), consultationsdomain.ErrBookingInvalidState), ShouldBeTrue)

			_, err := f.pool.Exec(ctx, `UPDATE consultation_bookings SET scheduled_at = now() + interval '1 day' WHERE id = $1`, f.bookingID)
			So(err, ShouldBeNil)
			So(f.svc.ConfirmBooking(ctx, f.bookingID, f.adminID), ShouldBeNil)
			f.moveToPast()
			So(errors.Is(f.svc.CompleteBooking(ctx, f.bookingID, f.newUser(t)), consultationsdomain.ErrBookingNotFound), ShouldBeTrue)

			So(f.svc.CompleteBooking(ctx, f.bookingID, f.adminID), ShouldBeNil)
			status, _ := f.bookingState()
			So(status, ShouldEqual, "completed")
			So(f.auditCount(t, auditdomain.ActionCompleteBooking), ShouldEqual, 1)
			So(f.slotStatus(f.slotID), ShouldEqual, "booked")
		})

		Convey("A confirmed booking whose time has passed is marked as a no-show, audited, and keeps its slot", func() {
			So(f.svc.ConfirmBooking(ctx, f.bookingID, f.adminID), ShouldBeNil)
			So(errors.Is(f.svc.SetNoShowBooking(ctx, f.bookingID, f.adminID), consultationsdomain.ErrConsultationNotFinished), ShouldBeTrue)

			f.moveToPast()
			So(f.svc.SetNoShowBooking(ctx, f.bookingID, f.adminID), ShouldBeNil)

			status, _ := f.bookingState()
			So(status, ShouldEqual, "no_show")
			So(f.auditCount(t, auditdomain.ActionSetNoShowBooking), ShouldEqual, 1)
			So(f.slotStatus(f.slotID), ShouldEqual, "booked")
			So(errors.Is(f.svc.CancelBookingByUser(ctx, f.bookingID, f.owner), consultationsdomain.ErrBookingInvalidState), ShouldBeTrue)
		})

		Convey("A completed booking cannot be cancelled by the user", func() {
			So(f.svc.ConfirmBooking(ctx, f.bookingID, f.adminID), ShouldBeNil)
			f.moveToPast()
			So(f.svc.CompleteBooking(ctx, f.bookingID, f.adminID), ShouldBeNil)

			So(errors.Is(f.svc.CancelBookingByUser(ctx, f.bookingID, f.owner), consultationsdomain.ErrBookingInvalidState), ShouldBeTrue)
			So(f.slotStatus(f.slotID), ShouldEqual, "booked")
		})
	})
}

func TestAdminActionsLimitedToSlotConsultant_Integration(t *testing.T) {
	Convey("Given a committed booking and an admin who is not the consultant of its slot", t, func() {
		f := newBookedFixture(t)
		ctx := context.Background()
		stranger := f.newUser(t)

		Convey("Confirming, cancelling and adding notes are refused as not found and change nothing", func() {
			So(errors.Is(f.svc.ConfirmBooking(ctx, f.bookingID, stranger), consultationsdomain.ErrBookingNotFound), ShouldBeTrue)
			So(errors.Is(f.svc.CancelBookingByAdmin(ctx, f.bookingID, stranger), consultationsdomain.ErrBookingNotFound), ShouldBeTrue)
			notes := consultationsdomain.AddBookingNotesRequest{BookingID: f.bookingID, AdminUserID: stranger, Notes: "x"}
			So(errors.Is(f.svc.AddNotesToBooking(ctx, notes), consultationsdomain.ErrBookingNotFound), ShouldBeTrue)

			status, handledBy := f.bookingState()
			So(status, ShouldEqual, "created")
			So(handledBy, ShouldBeNil)
			So(f.slotStatus(f.slotID), ShouldEqual, "booked")
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM admin_actions WHERE target_id = $1`, f.bookingID), ShouldEqual, 0)
		})

		Convey("Brief notes are refused as not found", func() {
			briefID := f.briefOf(f.bookingID)

			err := f.svc.AddNotesToBrief(ctx, consultationsdomain.AddBriefNotesRequest{BriefID: briefID, AdminUserID: stranger, ReviewNotes: "x"})

			So(errors.Is(err, consultationsdomain.ErrBriefNotFound), ShouldBeTrue)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM consultation_briefs WHERE id = $1 AND review_notes IS NOT NULL`, briefID), ShouldEqual, 0)
		})
	})
}

func TestBookingNotesAndLists_Integration(t *testing.T) {
	Convey("Given a committed booking and a real transactor", t, func() {
		f := newBookedFixture(t)
		ctx := context.Background()
		page := pagination.NewParams(1, 10)

		Convey("Notes are stored and audited in the same transaction", func() {
			err := f.svc.AddNotesToBooking(ctx, consultationsdomain.AddBookingNotesRequest{
				BookingID: f.bookingID, AdminUserID: f.adminID, Notes: "  call at noon  ",
			})
			So(err, ShouldBeNil)

			var notes string
			So(f.pool.QueryRow(ctx, `SELECT notes FROM consultation_bookings WHERE id = $1`, f.bookingID).Scan(&notes), ShouldBeNil)
			So(notes, ShouldEqual, "call at noon")
			So(f.auditCount(t, auditdomain.ActionAddNotes), ShouldEqual, 1)
		})

		Convey("Notes on an unknown booking are refused and not audited", func() {
			err := f.svc.AddNotesToBooking(ctx, consultationsdomain.AddBookingNotesRequest{BookingID: unknownUUID, AdminUserID: f.adminID, Notes: "x"})

			So(errors.Is(err, consultationsdomain.ErrBookingNotFound), ShouldBeTrue)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM admin_actions WHERE target_id = $1`, unknownUUID), ShouldEqual, 0)
		})

		Convey("The user sees the booking in their list, the admin sees it in the admin list", func() {
			mine, total, err := f.svc.GetUserBookings(ctx, f.owner, page)
			So(err, ShouldBeNil)
			So(total, ShouldEqual, 1)
			So(mine, ShouldHaveLength, 1)
			So(mine[0].ID, ShouldEqual, f.bookingID)

			none, total, err := f.svc.GetUserBookings(ctx, f.newUser(t), page)
			So(err, ShouldBeNil)
			So(total, ShouldEqual, 0)
			So(none, ShouldBeEmpty)

			So(f.svc.ConfirmBooking(ctx, f.bookingID, f.adminID), ShouldBeNil)
			listed, total, err := f.svc.GetAdminBookings(ctx, consultationsdomain.GetAdminBookingFilters{ConsultantID: &f.consultantID}, page)
			So(err, ShouldBeNil)
			So(total, ShouldEqual, 1)
			So(listed, ShouldHaveLength, 1)
			So(listed[0].ID, ShouldEqual, f.bookingID)
		})
	})
}
