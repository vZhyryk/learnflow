package consultationsservice

import (
	"context"
	"fmt"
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
	actionArgs                   []any
	booking                      *consultationsdomain.Booking
	slot                         *consultationsdomain.Slot
	action                       *auditdomain.AdminAction
	freed                        string
	freedBy                      string
	lookedUpBy                   string
	movedBrief, movedBy, movedTo string
	oldSlot                      *consultationsdomain.Slot
	users                        map[string]*consultationsdomain.User
	emits                        [][]any
	repos                        testRepos
	replaced                     *reminderCall
	cancelledReminders           []string
	reminderErr                  error

	getBookingErr, bookingActionErr, freeErr, auditErr error
	scheduleErr, updateBriefErr, updateBookingErr      error
	getSlotErr                                         error
}

// reminderCall is one recorded ReplaceReminders call.
type reminderCall struct {
	bookingID, clientID, consultantID string
	plans                             []consultationsdomain.ReminderPlan
}

func newActionFixture() *actionFixture {
	f := &actionFixture{
		booking: &consultationsdomain.Booking{
			ID: bookingID, UserID: userID, SlotID: slotA, BriefID: briefID,
			Status: consultationsdomain.ConfirmedBookingStatus,
		},
		slot: &consultationsdomain.Slot{
			ID: slotB, Date: time.Now().AddDate(0, 0, 10).Truncate(24 * time.Hour), StartTime: "10:00",
			Status: consultationsdomain.SlotStatusAvailable, ConsultantID: consultantID, DurationMinutes: 60,
		},
		oldSlot: &consultationsdomain.Slot{
			ID: slotA, Date: time.Now().AddDate(0, 0, 5).Truncate(24 * time.Hour), StartTime: "09:00",
			Status: consultationsdomain.SlotStatusAvailable, ConsultantID: consultantID, DurationMinutes: 60,
		},
		users: map[string]*consultationsdomain.User{
			userID:           {ID: userID, FirstName: "Bob", LastName: "Kowalski", Email: "bob@example.com", Active: true},
			consultantID:     {ID: consultantID, FirstName: "Anna", LastName: "Nowak", Email: "anna@example.com", Active: true, Admin: true},
			prevConsultantID: {ID: prevConsultantID, FirstName: "Ola", LastName: "Lis", Email: "ola@example.com", Active: true, Admin: true},
		},
	}
	scheduled := time.Now().Add(72 * time.Hour)
	f.booking.ScheduledAt = scheduled

	record := func(name string, err *error) func(...any) error {
		return func(args ...any) error {
			f.calls = append(f.calls, name)
			f.actionArgs = args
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
		getBookingByIDByAdmin: func(_ context.Context, _, adminID string) (*consultationsdomain.Booking, error) {
			f.calls = append(f.calls, "get_booking")
			f.lookedUpBy = adminID
			return f.booking, f.getBookingErr
		},
		confirmBooking:       func(_ context.Context, bookingID, actorID string) error { return confirm(bookingID, actorID) },
		cancelBookingByUser:  func(_ context.Context, bookingID, actorID string) error { return cancelUser(bookingID, actorID) },
		cancelBookingByAdmin: func(_ context.Context, bookingID, actorID string) error { return cancelAdmin(bookingID, actorID) },
		completeBooking:      func(_ context.Context, bookingID, actorID string) error { return complete(bookingID, actorID) },
		setNoShowBooking:     func(_ context.Context, bookingID, actorID string) error { return noShow(bookingID, actorID) },
		updateBookingSlot: func(context.Context, string, string, time.Time) error {
			f.calls = append(f.calls, "update_booking")
			return f.updateBookingErr
		},
		replaceReminders: func(_ context.Context, bookingID, clientID, consultantID string, plans []consultationsdomain.ReminderPlan) error {
			f.replaced = &reminderCall{bookingID, clientID, consultantID, plans}
			return f.reminderErr
		},
		cancelReminders: func(_ context.Context, bookingID string) error {
			f.cancelledReminders = append(f.cancelledReminders, bookingID)
			return f.reminderErr
		},
	}
	slots := f.slotRepo()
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
	f.repos = testRepos{slot: slots, brief: briefs, booking: bookings, action: actions}
	f.svc = newTestBookingServiceWithOutbox(f.repos, testutil.NewRecordingOutbox(&f.emits))

	return f
}

// slotRepo records the slot calls of the booking actions and serves the fixture slots and users.
func (f *actionFixture) slotRepo() *mockSlotRepo {
	return &mockSlotRepo{
		freeSlot: func(_ context.Context, id, by string) (*consultationsdomain.Slot, error) {
			f.calls = append(f.calls, "free_slot")
			f.freed, f.freedBy = id, by
			if f.freeErr != nil {
				return nil, f.freeErr
			}
			return f.oldSlot, nil
		},
		getUserByID: func(_ context.Context, id string) (*consultationsdomain.User, error) {
			user, ok := f.users[id]
			if !ok {
				return nil, consultationsdomain.ErrUserNotFound
			}
			return user, nil
		},
		getSlotByID: func(context.Context, string) (*consultationsdomain.Slot, error) {
			f.calls = append(f.calls, "get_slot")
			if f.getSlotErr != nil {
				return nil, f.getSlotErr
			}
			return f.slot, nil
		},
		scheduleBookSlot: func(context.Context, string, string) error {
			f.calls = append(f.calls, "book_slot")
			return f.scheduleErr
		},
	}
}

func TestConfirmBooking(t *testing.T) {
	Convey("Given a booking to confirm", t, func() {
		f := newActionFixture()

		Convey("When the booking is confirmed, the admin action is audited", func() {
			err := f.svc.ConfirmBooking(context.Background(), bookingID, admin)

			So(err, ShouldBeNil)
			So(f.calls, ShouldResemble, []string{"get_booking", "confirm", "audit"})
			So(f.lookedUpBy, ShouldEqual, admin)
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

			err := f.svc.ConfirmBooking(context.Background(), bookingID, admin)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.ConfirmBooking: audit")
			So(f.calls, ShouldResemble, []string{"get_booking", "confirm", "audit"})
		})
	})
}

type finishSpec struct {
	method     string
	callName   string
	actionType auditdomain.AdminActionType
	run        func(ctx context.Context, svc *Service, id, adminID string) error
}

func finishedFixture() *actionFixture {
	f := newActionFixture()
	f.slot.DurationMinutes = consultationsdomain.DurationMinutes
	f.booking.ScheduledAt = time.Now().Add(-consultationsdomain.DurationMinutes*time.Minute - time.Hour)

	return f
}

func runFinishBookingScenarios(t *testing.T, spec finishSpec) {
	Convey("Given a confirmed booking that may be finished by "+spec.method, t, func() {
		f := finishedFixture()

		Convey("When the consultation is over, the booking is updated and the admin action is audited", func() {
			err := spec.run(context.Background(), f.svc, bookingID, admin)

			So(err, ShouldBeNil)
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot", spec.callName, "audit"})
			So(f.action.AdminUserID, ShouldEqual, admin)
			So(f.action.ActionType, ShouldEqual, spec.actionType)
			So(f.action.TargetType, ShouldEqual, auditdomain.TargetBooking)
			So(f.action.TargetID, ShouldEqual, bookingID)
		})

		Convey("When the consultation has not started yet, nothing is updated", func() {
			f.booking.ScheduledAt = time.Now().Add(time.Hour)
			err := spec.run(context.Background(), f.svc, bookingID, admin)

			So(err, ShouldEqual, consultationsdomain.ErrConsultationNotFinished)
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot"})
		})

		Convey("When the consultation is still in progress, nothing is updated", func() {
			f.booking.ScheduledAt = time.Now().Add(-time.Minute)
			err := spec.run(context.Background(), f.svc, bookingID, admin)

			So(err, ShouldEqual, consultationsdomain.ErrConsultationNotFinished)
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot"})
		})

		Convey("When the booking does not exist, nothing is updated", func() {
			f.getBookingErr = consultationsdomain.ErrBookingNotFound
			err := spec.run(context.Background(), f.svc, bookingID, admin)

			So(err, ShouldWrap, consultationsdomain.ErrBookingNotFound)
			So(err.Error(), ShouldContainSubstring, "service."+spec.method)
			So(f.calls, ShouldResemble, []string{"get_booking"})
		})

		Convey("When the slot cannot be loaded, nothing is updated", func() {
			f.getSlotErr = testutil.ErrDBUnexpected
			err := spec.run(context.Background(), f.svc, bookingID, admin)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service."+spec.method)
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot"})
		})

		Convey("When the booking state does not allow it, nothing is audited", func() {
			f.bookingActionErr = consultationsdomain.ErrBookingInvalidState
			err := spec.run(context.Background(), f.svc, bookingID, admin)

			So(err, ShouldWrap, consultationsdomain.ErrBookingInvalidState)
			So(err.Error(), ShouldContainSubstring, "service."+spec.method)
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot", spec.callName})
		})

		Convey("When the audit write fails", func() {
			f.auditErr = testutil.ErrDBUnexpected
			err := spec.run(context.Background(), f.svc, bookingID, admin)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service."+spec.method+": audit")
		})
	})
}

func TestCompleteBooking(t *testing.T) {
	runFinishBookingScenarios(t, finishSpec{
		method:     "CompleteBooking",
		callName:   "complete",
		actionType: auditdomain.ActionCompleteBooking,
		run: func(ctx context.Context, svc *Service, id, adminID string) error {
			return svc.CompleteBooking(ctx, id, adminID)
		},
	})
}

func TestSetNoShowBooking(t *testing.T) {
	runFinishBookingScenarios(t, finishSpec{
		method:     "SetNoShowBooking",
		callName:   "no_show",
		actionType: auditdomain.ActionSetNoShowBooking,
		run: func(ctx context.Context, svc *Service, id, adminID string) error {
			return svc.SetNoShowBooking(ctx, id, adminID)
		},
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

		Convey("When the freed slot has a negative duration, the cancel fails with the cause", func() {
			f.oldSlot.DurationMinutes = -30
			err := f.svc.CancelBookingByUser(context.Background(), bookingID, userID)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "negative duration")
		})

		Convey("When the booking starts in less than the minimum notice, nothing is cancelled", func() {
			f.booking.ScheduledAt = time.Now().Add(consultationsdomain.CancelMinNotice / 2)
			err := f.svc.CancelBookingByUser(context.Background(), bookingID, userID)

			So(err, ShouldEqual, consultationsdomain.ErrCancelTooLate)
			So(f.calls, ShouldResemble, []string{"get_booking"})
		})

		Convey("When the booking is no longer live, the repository decides the state error and the slot is left alone", func() {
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

		Convey("When freeing the slot fails", func() {
			f.freeErr = testutil.ErrDBUnexpected
			err := f.svc.CancelBookingByUser(context.Background(), bookingID, userID)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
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
			So(f.actionArgs, ShouldResemble, []any{bookingID, admin})
			So(f.action.AdminUserID, ShouldEqual, admin)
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

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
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
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot", "update_brief", "book_slot", "update_booking", "free_slot"})
			So(f.freed, ShouldEqual, slotA)
		})

		Convey("Every notification carries when the reschedule happened, so a later move is not a duplicate", func() {
			So(f.svc.RescheduleBooking(context.Background(), req), ShouldBeNil)

			So(f.emits, ShouldNotBeEmpty)
			for _, emit := range f.emits {
				So(fmt.Sprint(emit), ShouldContainSubstring, `"rescheduled_at":"20`)
			}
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

		Convey("When the booking is no longer live, it cannot be moved, whatever its start time", func() {
			for _, status := range []consultationsdomain.BookingStatus{
				consultationsdomain.CancelledBookingStatus,
				consultationsdomain.CompletedBookingStatus,
				consultationsdomain.NoShowBookingStatus,
			} {
				f.calls = nil
				f.booking.Status = status
				err := f.svc.RescheduleBooking(context.Background(), req)

				So(err, ShouldEqual, consultationsdomain.ErrBookingNotReschedulable)
				So(f.calls, ShouldResemble, []string{"get_booking"})
			}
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

func TestRescheduleBookingNotificationFailures(t *testing.T) {
	Convey("Given a booking the user moves to another slot", t, func() {
		f := newActionFixture()
		req := consultationsdomain.RescheduleBookingRequest{BookingID: bookingID, UserID: userID, SlotID: slotB}

		Convey("When the new slot has a negative duration, the reschedule fails with the cause", func() {
			f.slot.DurationMinutes = -30
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "negative duration")
		})

		Convey("When a notification cannot be written, the reschedule fails with the cause", func() {
			So(f.svc.RescheduleBooking(context.Background(), req), ShouldBeNil)
			emitted := len(f.emits)
			So(emitted, ShouldBeGreaterThan, 1)

			for ok := 0; ok < emitted; ok++ {
				failing := newActionFixture()
				failing.svc.outbox = testutil.NewFailingOutboxAfter(ok, testutil.ErrDBUnexpected)

				err := failing.svc.RescheduleBooking(context.Background(), req)

				So(err, ShouldWrap, testutil.ErrDBUnexpected)
				So(err.Error(), ShouldContainSubstring, "service.notifyRescheduled")
			}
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
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot"})
		})

		Convey("When the new slot starts sooner than the minimum notice", func() {
			soon := time.Now().In(f.svc.schedule.Location).Add(consultationsdomain.BookingMinNotice / 2)
			f.slot.Date = time.Date(soon.Year(), soon.Month(), soon.Day(), 0, 0, 0, 0, time.UTC)
			f.slot.StartTime = soon.Format("15:04")
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrSlotNotAvailable)
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot"})
		})

		Convey("When the new slot is taken between the read and the update", func() {
			f.scheduleErr = consultationsdomain.ErrSlotNotAvailable
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrSlotNotAvailable)
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot", "update_brief", "book_slot"})
		})

		Convey("When moving the brief fails, the slot, the booking and the old slot are left alone", func() {
			f.updateBriefErr = testutil.ErrDBUnexpected
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.RescheduleBooking")
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot", "update_brief"})
		})

		Convey("When moving the booking fails, the old slot is left alone", func() {
			f.updateBookingErr = testutil.ErrDBUnexpected
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.RescheduleBooking")
			So(f.calls, ShouldResemble, []string{"get_booking", "get_slot", "update_brief", "book_slot", "update_booking"})
		})

		Convey("When freeing the old slot fails", func() {
			f.freeErr = testutil.ErrDBUnexpected
			err := f.svc.RescheduleBooking(context.Background(), req)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.RescheduleBooking")
		})
	})
}

func TestAddNotesToBooking(t *testing.T) {
	Convey("Given a notes request", t, func() {
		f := newActionFixture()
		var gotNotes, gotID string
		bookings := &mockBookingRepo{
			getBookingByIDByAdmin: func(_ context.Context, _, adminID string) (*consultationsdomain.Booking, error) {
				f.lookedUpBy = adminID
				return f.booking, f.getBookingErr
			},
			addNotesToBooking: func(_ context.Context, notes, id string) error {
				gotNotes, gotID = notes, id
				return f.bookingActionErr
			},
		}
		svc := newTestBookingService(&mockSlotRepo{}, &mockBriefRepo{}, bookings, &mockActionRepo{createAdminAction: func(_ context.Context, action *auditdomain.AdminAction) error {
			f.action = action
			return f.auditErr
		}})
		req := consultationsdomain.AddBookingNotesRequest{BookingID: bookingID, AdminUserID: admin, Notes: "  call at noon  "}

		Convey("When the notes are saved, they are trimmed and the action is audited", func() {
			So(svc.AddNotesToBooking(context.Background(), req), ShouldBeNil)
			So(gotNotes, ShouldEqual, "call at noon")
			So(gotID, ShouldEqual, bookingID)
			So(f.lookedUpBy, ShouldEqual, admin)
			So(f.action.ActionType, ShouldEqual, auditdomain.ActionAddNotes)
			So(f.action.TargetType, ShouldEqual, auditdomain.TargetBooking)
			So(f.action.TargetID, ShouldEqual, bookingID)
			So(f.action.AdminUserID, ShouldEqual, admin)
		})

		Convey("When the booking is not on the admin's slot, nothing is saved or audited", func() {
			f.getBookingErr = consultationsdomain.ErrBookingNotFound
			err := svc.AddNotesToBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrBookingNotFound)
			So(gotNotes, ShouldBeEmpty)
			So(f.action, ShouldBeNil)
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

			So(svc.AddNotesToBooking(context.Background(), req), ShouldWrap, testutil.ErrDBUnexpected)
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
