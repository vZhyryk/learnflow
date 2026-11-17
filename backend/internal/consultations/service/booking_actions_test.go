package consultationservice

import (
	"context"
	"testing"
	"time"

	auditdomain "learnflow_backend/internal/audit/domain"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

// actionFixture records the calls of every dependency the booking actions touch, in order.
type actionFixture struct {
	svc                          *Service
	calls                        []string
	booking                      *consultationsdomain.Booking
	slot                         *consultationsdomain.Slot
	action                       *auditdomain.AdminAction
	freed                        string
	freedBy                      string
	movedBrief, movedBy, movedTo string

	getBookingErr, bookingActionErr, freeErr, auditErr error
	scheduleErr, updateBriefErr, updateBookingErr      error
}

func newActionFixture() *actionFixture {
	f := &actionFixture{
		booking: &consultationsdomain.Booking{
			ID: bookingID, UserID: userID, SlotID: slotA, BriefID: briefID,
			Status: consultationsdomain.ConfirmedBookingStatus,
		},
		slot: &consultationsdomain.Slot{
			ID: slotB, Date: time.Now().AddDate(0, 0, 10).Truncate(24 * time.Hour), StartTime: "10:00",
			Status: consultationsdomain.SlotStatusAvailable,
		},
	}
	scheduled := time.Now().Add(72 * time.Hour)
	f.booking.ScheduledAt = scheduled

	record := func(name string, err *error) func(...any) error {
		return func(...any) error {
			f.calls = append(f.calls, name)
			return *err
		}
	}
	confirm, cancelUser, cancelAdmin, complete := record("confirm", &f.bookingActionErr), record("cancel_user", &f.bookingActionErr),
		record("cancel_admin", &f.bookingActionErr), record("complete", &f.bookingActionErr)
	noShow := record("no_show", &f.bookingActionErr)

	bookings := &mockBookingRepo{
		getBookingByIDByUser: func(context.Context, string, string) (*consultationsdomain.Booking, error) {
			f.calls = append(f.calls, "get_booking")
			return f.booking, f.getBookingErr
		},
		getBookingByIDByAdmin: func(context.Context, string) (*consultationsdomain.Booking, error) {
			f.calls = append(f.calls, "get_booking")
			return f.booking, f.getBookingErr
		},
		confirmBooking:       func(context.Context, string, string) error { return confirm() },
		cancelBookingByUser:  func(context.Context, string, string) error { return cancelUser() },
		cancelBookingByAdmin: func(context.Context, string, string) error { return cancelAdmin() },
		completeBooking:      func(context.Context, string, string) error { return complete() },
		setNoShowBooking:     func(context.Context, string, string) error { return noShow() },
		updateBookingSlot: func(context.Context, string, string, time.Time) error {
			f.calls = append(f.calls, "update_booking")
			return f.updateBookingErr
		},
	}
	slots := &mockSlotRepo{
		freeSlot: func(_ context.Context, id, by string) error {
			f.calls = append(f.calls, "free_slot")
			f.freed, f.freedBy = id, by
			return f.freeErr
		},
		getSlotByID: func(context.Context, string) (*consultationsdomain.Slot, error) {
			f.calls = append(f.calls, "get_slot")
			return f.slot, nil
		},
		scheduleBookSlot: func(context.Context, string, string) error {
			f.calls = append(f.calls, "book_slot")
			return f.scheduleErr
		},
	}
	briefs := &mockBriefRepo{
		updateSlotBrief: func(_ context.Context, briefID, userID, slotID string) error {
			f.calls = append(f.calls, "update_brief")
			f.movedBrief, f.movedBy, f.movedTo = briefID, userID, slotID
			return f.updateBriefErr
		},
	}
	actions := &mockActionRepo{createAdminAction: func(_ context.Context, action *auditdomain.AdminAction) error {
		f.calls = append(f.calls, "audit")
		f.action = action
		return f.auditErr
	}}
	f.svc = newTestBookingService(slots, briefs, bookings, actions)

	return f
}

func TestConfirmBooking(t *testing.T) {
	Convey("Given a booking to confirm", t, func() {
		f := newActionFixture()

		Convey("When the booking is confirmed, the admin action is audited", func() {
			err := f.svc.ConfirmBooking(context.Background(), bookingID, admin)

			So(err, ShouldBeNil)
			So(f.calls, ShouldResemble, []string{"get_booking", "confirm", "audit"})
			So(f.action.AdminUserID, ShouldEqual, admin)
			So(f.action.ActionType, ShouldEqual, auditdomain.ActionConfirmBooking)
			So(f.action.TargetType, ShouldEqual, auditdomain.TargetBooking)
			So(f.action.TargetID, ShouldEqual, bookingID)
		})

		Convey("When the booking does not exist, nothing is confirmed", func() {
			f.getBookingErr = consultationsdomain.ErrBookingNotFound
			err := f.svc.ConfirmBooking(context.Background(), bookingID, admin)

			So(err, ShouldWrap, consultationsdomain.ErrBookingNotFound)
			So(err.Error(), ShouldContainSubstring, "service.ConfirmBooking")
			So(f.calls, ShouldResemble, []string{"get_booking"})
		})

		Convey("When the booking is not in a confirmable state, nothing is audited", func() {
			f.bookingActionErr = consultationsdomain.ErrBookingInvalidState
			err := f.svc.ConfirmBooking(context.Background(), bookingID, admin)

			So(err, ShouldWrap, consultationsdomain.ErrBookingInvalidState)
			So(err.Error(), ShouldContainSubstring, "service.ConfirmBooking")
			So(f.calls, ShouldResemble, []string{"get_booking", "confirm"})
		})

		Convey("When the audit write fails", func() {
			f.auditErr = testutil.ErrDBUnexpected

			So(f.svc.ConfirmBooking(context.Background(), bookingID, admin), ShouldNotBeNil)
		})
	})
}

func TestCompleteBooking(t *testing.T) {
	Convey("Given a booking to complete", t, func() {
		f := newActionFixture()
		f.slot.DurationMinutes = consultationsdomain.DurationMinutes
		f.booking.ScheduledAt = time.Now().Add(-consultationsdomain.DurationMinutes*time.Minute - time.Hour)

		Convey("When the consultation is over, it is completed and the admin action is audited", func() {
			err := f.svc.CompleteBooking(context.Background(), bookingID, admin)

			So(err, ShouldBeNil)
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot", "complete", "audit"})
			So(f.action.ActionType, ShouldEqual, auditdomain.ActionCompleteBooking)
			So(f.action.TargetID, ShouldEqual, bookingID)
		})

		Convey("When the consultation has not finished yet, nothing is completed", func() {
			f.booking.ScheduledAt = time.Now().Add(time.Hour)
			err := f.svc.CompleteBooking(context.Background(), bookingID, admin)

			So(err, ShouldEqual, consultationsdomain.ErrConsultationNotFinished)
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot"})
		})

		Convey("When the consultation is still in progress, nothing is completed", func() {
			f.booking.ScheduledAt = time.Now().Add(-time.Minute)
			err := f.svc.CompleteBooking(context.Background(), bookingID, admin)

			So(err, ShouldEqual, consultationsdomain.ErrConsultationNotFinished)
		})

		Convey("When the booking cannot be completed, nothing is audited", func() {
			f.bookingActionErr = consultationsdomain.ErrBookingInvalidState
			err := f.svc.CompleteBooking(context.Background(), bookingID, admin)

			So(err, ShouldWrap, consultationsdomain.ErrBookingInvalidState)
			So(err.Error(), ShouldContainSubstring, "service.CompleteBooking")
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot", "complete"})
		})
	})
}

func TestSetNoShowBooking(t *testing.T) {
	Convey("Given a confirmed booking that may be marked as a no-show", t, func() {
		f := newActionFixture()
		f.slot.DurationMinutes = consultationsdomain.DurationMinutes
		f.booking.ScheduledAt = time.Now().Add(-consultationsdomain.DurationMinutes*time.Minute - time.Hour)

		Convey("When the consultation is over, it is marked and the admin action is audited", func() {
			err := f.svc.SetNoShowBooking(context.Background(), bookingID, admin)

			So(err, ShouldBeNil)
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot", "no_show", "audit"})
			So(f.action.ActionType, ShouldEqual, auditdomain.ActionSetNoShowBooking)
			So(f.action.TargetID, ShouldEqual, bookingID)
		})

		Convey("When the consultation has not finished yet, nothing is marked", func() {
			f.booking.ScheduledAt = time.Now().Add(time.Hour)
			err := f.svc.SetNoShowBooking(context.Background(), bookingID, admin)

			So(err, ShouldEqual, consultationsdomain.ErrConsultationNotFinished)
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot"})
		})

		Convey("When the booking does not exist, nothing is marked", func() {
			f.getBookingErr = consultationsdomain.ErrBookingNotFound
			err := f.svc.SetNoShowBooking(context.Background(), bookingID, admin)

			So(err, ShouldWrap, consultationsdomain.ErrBookingNotFound)
			So(err.Error(), ShouldContainSubstring, "service.SetNoShowBooking")
		})

		Convey("When the booking state does not allow it, nothing is audited", func() {
			f.bookingActionErr = consultationsdomain.ErrBookingInvalidState
			err := f.svc.SetNoShowBooking(context.Background(), bookingID, admin)

			So(err, ShouldWrap, consultationsdomain.ErrBookingInvalidState)
			So(err.Error(), ShouldContainSubstring, "service.SetNoShowBooking")
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot", "no_show"})
		})
	})
}

func TestCancelBookingByUser(t *testing.T) {
	Convey("Given a booking the user wants to cancel", t, func() {
		f := newActionFixture()

		Convey("When it is cancelled, the booked slot is freed and no admin action is written", func() {
			err := f.svc.CancelBookingByUser(context.Background(), bookingID, userID)

			So(err, ShouldBeNil)
			So(f.calls, ShouldResemble, []string{"get_booking", "cancel_user", "free_slot"})
			So(f.freed, ShouldEqual, slotA)
			So(f.freedBy, ShouldEqual, userID)
		})

		Convey("When the booking starts in less than the minimum notice, nothing is cancelled", func() {
			f.booking.ScheduledAt = time.Now().Add(consultationsdomain.CancelMinNotice / 2)
			err := f.svc.CancelBookingByUser(context.Background(), bookingID, userID)

			So(err, ShouldEqual, consultationsdomain.ErrCancelTooLate)
			So(f.calls, ShouldResemble, []string{"get_booking"})
		})

		Convey("When the booking is already past its time but not live, the repository decides the state error", func() {
			f.booking.Status = consultationsdomain.CompletedBookingStatus
			f.booking.ScheduledAt = time.Now().Add(-time.Hour)
			f.bookingActionErr = consultationsdomain.ErrBookingInvalidState
			err := f.svc.CancelBookingByUser(context.Background(), bookingID, userID)

			So(err, ShouldWrap, consultationsdomain.ErrBookingInvalidState)
			So(f.calls, ShouldResemble, []string{"get_booking", "cancel_user"})
		})

		Convey("When the booking is not the user's, nothing is cancelled", func() {
			f.getBookingErr = consultationsdomain.ErrBookingNotFound
			err := f.svc.CancelBookingByUser(context.Background(), bookingID, userID)

			So(err, ShouldWrap, consultationsdomain.ErrBookingNotFound)
			So(f.calls, ShouldResemble, []string{"get_booking"})
		})

		Convey("When the booking is already cancelled, the slot is left alone", func() {
			f.bookingActionErr = consultationsdomain.ErrBookingInvalidState
			err := f.svc.CancelBookingByUser(context.Background(), bookingID, userID)

			So(err, ShouldWrap, consultationsdomain.ErrBookingInvalidState)
			So(f.calls, ShouldResemble, []string{"get_booking", "cancel_user"})
		})

		Convey("When freeing the slot fails", func() {
			f.freeErr = testutil.ErrDBUnexpected
			err := f.svc.CancelBookingByUser(context.Background(), bookingID, userID)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "service.CancelBookingByUser")
		})
	})
}

func TestCancelBookingByAdmin(t *testing.T) {
	Convey("Given a booking the admin wants to cancel", t, func() {
		f := newActionFixture()

		Convey("When it is cancelled, the slot is freed and the action is audited", func() {
			err := f.svc.CancelBookingByAdmin(context.Background(), bookingID, admin)

			So(err, ShouldBeNil)
			So(f.calls, ShouldResemble, []string{"get_booking", "cancel_admin", "free_slot", "audit"})
			So(f.freed, ShouldEqual, slotA)
			So(f.freedBy, ShouldEqual, admin)
			So(f.action.ActionType, ShouldEqual, auditdomain.ActionCancelBooking)
			So(f.action.TargetType, ShouldEqual, auditdomain.TargetBooking)
			So(f.action.TargetID, ShouldEqual, bookingID)
		})

		Convey("When the booking does not exist", func() {
			f.getBookingErr = consultationsdomain.ErrBookingNotFound
			err := f.svc.CancelBookingByAdmin(context.Background(), bookingID, admin)

			So(err, ShouldWrap, consultationsdomain.ErrBookingNotFound)
			So(f.calls, ShouldResemble, []string{"get_booking"})
		})

		Convey("When the booking was confirmed by another admin, the slot is left alone", func() {
			f.bookingActionErr = consultationsdomain.ErrBookingInvalidState
			err := f.svc.CancelBookingByAdmin(context.Background(), bookingID, admin)

			So(err, ShouldWrap, consultationsdomain.ErrBookingInvalidState)
			So(f.calls, ShouldResemble, []string{"get_booking", "cancel_admin"})
		})

		Convey("When freeing the slot fails, nothing is audited", func() {
			f.freeErr = testutil.ErrDBUnexpected
			err := f.svc.CancelBookingByAdmin(context.Background(), bookingID, admin)

			So(err, ShouldNotBeNil)
			So(f.calls, ShouldResemble, []string{"get_booking", "cancel_admin", "free_slot"})
		})
	})
}

func TestRescheduleBooking(t *testing.T) {
	Convey("Given a booking the user wants to move to another slot", t, func() {
		f := newActionFixture()
		req := consultationsdomain.RescheduleBookingRequest{BookingID: bookingID, UserID: userID, SlotID: slotB}

		Convey("When the new slot is free, the old one is freed, the new one booked and the booking moved", func() {
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldBeNil)
			So(f.calls, ShouldResemble, []string{"get_booking", "free_slot", "get_slot", "book_slot", "update_brief", "update_booking"})
			So(f.freed, ShouldEqual, slotA)
		})

		Convey("The brief is moved by its own id, so other briefs on the old slot stay put", func() {
			So(f.svc.RescheduleBooking(context.Background(), req), ShouldBeNil)

			So(f.movedBrief, ShouldEqual, briefID)
			So(f.movedBy, ShouldEqual, userID)
			So(f.movedTo, ShouldEqual, slotB)
		})

		Convey("When the booking starts in less than the minimum notice, nothing changes", func() {
			soon := time.Now().Add(consultationsdomain.RescheduleMinNotice / 2)
			f.booking.ScheduledAt = soon
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldEqual, consultationsdomain.ErrRescheduleTooLate)
			So(f.calls, ShouldResemble, []string{"get_booking"})
		})

		Convey("When the booking is already cancelled, it cannot be moved", func() {
			f.booking.Status = consultationsdomain.CancelledBookingStatus
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldNotBeNil)
			So(f.calls, ShouldResemble, []string{"get_booking"})
		})

		Convey("When the new slot is the current one", func() {
			req.SlotID = slotA
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldEqual, consultationsdomain.ErrSameSlot)
			So(f.calls, ShouldResemble, []string{"get_booking"})
		})

		Convey("When the booking is not the user's", func() {
			f.getBookingErr = consultationsdomain.ErrBookingNotFound
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrBookingNotFound)
		})
	})
}

func TestRescheduleBookingTargetSlot(t *testing.T) {
	Convey("Given a booking the user wants to move to a slot that may not fit", t, func() {
		f := newActionFixture()
		req := consultationsdomain.RescheduleBookingRequest{BookingID: bookingID, UserID: userID, SlotID: slotB}

		Convey("When the new slot is not available", func() {
			f.slot.Status = consultationsdomain.SlotStatusBooked
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrSlotNotAvailable)
			So(f.calls, ShouldResemble, []string{"get_booking", "free_slot", "get_slot"})
		})

		Convey("When the new slot starts sooner than the minimum notice", func() {
			soon := time.Now().In(f.svc.schedule.Location).Add(consultationsdomain.BookingMinNotice / 2)
			f.slot.Date = time.Date(soon.Year(), soon.Month(), soon.Day(), 0, 0, 0, 0, time.UTC)
			f.slot.StartTime = soon.Format("15:04")
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrSlotNotAvailable)
			So(f.calls, ShouldResemble, []string{"get_booking", "free_slot", "get_slot"})
		})

		Convey("When the new slot is taken between the read and the update", func() {
			f.scheduleErr = consultationsdomain.ErrSlotNotAvailable
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrSlotNotAvailable)
			So(f.calls, ShouldResemble, []string{"get_booking", "free_slot", "get_slot", "book_slot"})
		})

		Convey("When moving the brief or the booking fails", func() {
			f.updateBriefErr = testutil.ErrDBUnexpected
			So(f.svc.RescheduleBooking(context.Background(), req), ShouldNotBeNil)

			f.updateBriefErr = nil
			f.updateBookingErr = testutil.ErrDBUnexpected
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "service.RescheduleBooking")
		})

		Convey("When freeing the old slot fails", func() {
			f.freeErr = testutil.ErrDBUnexpected

			So(f.svc.RescheduleBooking(context.Background(), req), ShouldNotBeNil)
		})
	})
}

func TestAddNotesToBooking(t *testing.T) {
	Convey("Given a notes request", t, func() {
		f := newActionFixture()
		var gotNotes, gotID string
		bookings := &mockBookingRepo{addNotesToBooking: func(_ context.Context, notes, id string) error {
			gotNotes, gotID = notes, id
			return f.bookingActionErr
		}}
		svc := newTestBookingService(&mockSlotRepo{}, &mockBriefRepo{}, bookings, &mockActionRepo{createAdminAction: func(_ context.Context, action *auditdomain.AdminAction) error {
			f.action = action
			return f.auditErr
		}})
		req := consultationsdomain.AddBookingNotesRequest{BookingID: bookingID, AdminUserID: admin, Notes: "  call at noon  "}

		Convey("When the notes are saved, they are trimmed and the action is audited", func() {
			So(svc.AddNotesToBooking(context.Background(), req), ShouldBeNil)
			So(gotNotes, ShouldEqual, "call at noon")
			So(gotID, ShouldEqual, bookingID)
			So(f.action.ActionType, ShouldEqual, auditdomain.ActionAddNotes)
			So(f.action.TargetType, ShouldEqual, auditdomain.TargetBooking)
			So(f.action.TargetID, ShouldEqual, bookingID)
			So(f.action.AdminUserID, ShouldEqual, admin)
		})

		Convey("When the booking is not found, nothing is audited", func() {
			f.bookingActionErr = consultationsdomain.ErrBookingNotFound
			err := svc.AddNotesToBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrBookingNotFound)
			So(err.Error(), ShouldContainSubstring, "service.AddNotesToBooking")
			So(f.action, ShouldBeNil)
		})

		Convey("When the audit write fails", func() {
			f.auditErr = testutil.ErrDBUnexpected

			So(svc.AddNotesToBooking(context.Background(), req), ShouldNotBeNil)
		})
	})
}

func TestBookingLists(t *testing.T) {
	Convey("Given the booking lists", t, func() {
		params := pagination.NewParams(1, 10)
		var listErr error
		var gotUser string
		var gotFilters consultationsdomain.GetAdminBookingFilters
		bookings := &mockBookingRepo{
			getUserBookings: func(_ context.Context, user string, _ pagination.Params) ([]*consultationsdomain.UserBooking, int, error) {
				gotUser = user
				return []*consultationsdomain.UserBooking{{ID: "b1"}}, 1, listErr
			},
			getAdminBookings: func(_ context.Context, filters consultationsdomain.GetAdminBookingFilters, _ pagination.Params) ([]*consultationsdomain.AdminBooking, int, error) {
				gotFilters = filters
				return []*consultationsdomain.AdminBooking{{ID: "b1"}, {ID: "b2"}}, 2, listErr
			},
		}
		svc := newTestBookingService(&mockSlotRepo{}, &mockBriefRepo{}, bookings, &mockActionRepo{})

		Convey("GetUserBookings returns the user's page", func() {
			got, total, err := svc.GetUserBookings(context.Background(), userID, params)

			So(err, ShouldBeNil)
			So(total, ShouldEqual, 1)
			So(got, ShouldHaveLength, 1)
			So(gotUser, ShouldEqual, userID)
		})

		Convey("GetUserBookings wraps a repository error", func() {
			listErr = testutil.ErrDBUnexpected
			got, total, err := svc.GetUserBookings(context.Background(), userID, params)

			So(got, ShouldBeNil)
			So(total, ShouldEqual, 0)
			So(err.Error(), ShouldContainSubstring, "service.GetUserBookings")
		})

		Convey("GetAdminBookings passes the filters through", func() {
			handledBy, yes := admin, true
			filters := consultationsdomain.GetAdminBookingFilters{ConsultantID: &handledBy, IsConfirmedFilterAdded: &yes}
			got, total, err := svc.GetAdminBookings(context.Background(), filters, params)

			So(err, ShouldBeNil)
			So(total, ShouldEqual, 2)
			So(got, ShouldHaveLength, 2)
			So(gotFilters, ShouldResemble, filters)
		})

		Convey("GetAdminBookings wraps a repository error", func() {
			listErr = testutil.ErrDBUnexpected
			_, _, err := svc.GetAdminBookings(context.Background(), consultationsdomain.GetAdminBookingFilters{}, params)

			So(err.Error(), ShouldContainSubstring, "service.GetAdminBookings")
		})
	})
}
