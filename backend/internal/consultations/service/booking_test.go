package consultationsservice

import (
	"context"
	"strings"
	"testing"
	"time"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

const bookingID = "66666666-6666-4666-8666-666666666666"

type bookingFixture struct {
	slot           *consultationsdomain.Slot
	svc            *Service
	calls          []string
	gotBrief       *consultationsdomain.Brief
	gotBooking     *consultationsdomain.Booking
	scheduledSlot  string
	scheduledBy    string
	getSlotErr     error
	scheduleErr    error
	createBriefErr error
	createBookErr  error
	users          map[string]*consultationsdomain.User
	emits          [][]any
	reminders      *reminderCall
	reminderErr    error
	upcoming       int
	upcomingErr    error
	countedFor     string
}

func newBookingFixture() *bookingFixture {
	f := &bookingFixture{
		slot: &consultationsdomain.Slot{
			ID:              slotA,
			Date:            time.Now().AddDate(0, 0, 10).Truncate(24 * time.Hour),
			StartTime:       "10:00",
			Status:          consultationsdomain.SlotStatusAvailable,
			ConsultantID:    consultantID,
			DurationMinutes: 60,
		},
		users: map[string]*consultationsdomain.User{
			userID:       {ID: userID, FirstName: "Bob", LastName: "Kowalski", Email: "bob@example.com", Active: true},
			consultantID: {ID: consultantID, FirstName: "Anna", LastName: "Nowak", Email: "anna@example.com", Active: true, Admin: true},
		},
	}

	slots := &mockSlotRepo{
		getSlotByID: func(_ context.Context, _ string) (*consultationsdomain.Slot, error) {
			f.calls = append(f.calls, "get_slot")
			return f.slot, f.getSlotErr
		},
		scheduleBookSlot: func(_ context.Context, id, updatedBy string) error {
			f.calls = append(f.calls, "book_slot")
			f.scheduledSlot, f.scheduledBy = id, updatedBy
			return f.scheduleErr
		},
		getUserByID: func(_ context.Context, id string) (*consultationsdomain.User, error) {
			user, ok := f.users[id]
			if !ok {
				return nil, consultationsdomain.ErrUserNotFound
			}
			return user, nil
		},
	}
	briefs := &mockBriefRepo{
		createBrief: func(_ context.Context, brief *consultationsdomain.Brief) (*consultationsdomain.Brief, error) {
			f.calls = append(f.calls, "create_brief")
			f.gotBrief = brief
			if f.createBriefErr != nil {
				return nil, f.createBriefErr
			}
			return &consultationsdomain.Brief{ID: briefID}, nil
		},
	}
	bookings := &mockBookingRepo{
		lockAndCountUpcoming: func(_ context.Context, userID string) (int, error) {
			f.countedFor = userID
			return f.upcoming, f.upcomingErr
		},
		createBooking: func(_ context.Context, booking *consultationsdomain.Booking) (*consultationsdomain.Booking, error) {
			f.calls = append(f.calls, "create_booking")
			f.gotBooking = booking
			if f.createBookErr != nil {
				return nil, f.createBookErr
			}
			return &consultationsdomain.Booking{ID: bookingID, UserID: booking.UserID}, nil
		},
		replaceReminders: func(_ context.Context, bookingID, clientID, consultantID string, plans []consultationsdomain.ReminderPlan) error {
			f.reminders = &reminderCall{bookingID, clientID, consultantID, plans}
			return f.reminderErr
		},
	}
	f.svc = newTestBookingServiceWithOutbox(testRepos{slot: slots, brief: briefs, booking: bookings, action: &mockActionRepo{}}, testutil.NewRecordingOutbox(&f.emits))

	return f
}

func bookingRequestFor(userID, slotID string) consultationsdomain.CreateBookingRequest {
	return consultationsdomain.CreateBookingRequest{
		UserID:   userID,
		SlotID:   slotID,
		GoalType: consultationsdomain.AnalyzeSituationBriefGoal,
		Goal:     "  understand what went wrong  ",
		Context:  strings.Repeat("c", 500),
	}
}

func bookingRequest() consultationsdomain.CreateBookingRequest {
	return bookingRequestFor(userID, slotA)
}

func TestCreateBooking(t *testing.T) {
	Convey("Given a booking request", t, func() {
		f := newBookingFixture()
		req := bookingRequest()

		Convey("When the slot is free, it books the slot, then stores the brief and the booking", func() {
			id, err := f.svc.CreateBooking(context.Background(), req)

			So(err, ShouldBeNil)
			So(id, ShouldEqual, bookingID)
			So(f.calls, ShouldResemble, []string{"get_slot", "book_slot", "create_brief", "create_booking"})
			So(f.scheduledSlot, ShouldEqual, slotA)
			So(f.scheduledBy, ShouldEqual, userID)
			So(f.gotBrief.SlotID, ShouldEqual, slotA)
			So(f.gotBrief.UserID, ShouldEqual, userID)
			So(f.gotBrief.Goal, ShouldEqual, "understand what went wrong")
			So(f.gotBooking.BriefID, ShouldEqual, briefID)
			So(f.gotBooking.SlotID, ShouldEqual, slotA)
			So(f.gotBooking.UserID, ShouldEqual, userID)
		})

		Convey("A user at the limit of upcoming bookings gets no other one", func() {
			f.upcoming = consultationsdomain.MaxUpcomingBookings

			_, err := f.svc.CreateBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrTooManyBookings)
			So(f.countedFor, ShouldEqual, userID)
			So(f.calls, ShouldBeEmpty)
		})

		Convey("Below the limit the booking is made", func() {
			f.upcoming = consultationsdomain.MaxUpcomingBookings - 1

			_, err := f.svc.CreateBooking(context.Background(), req)

			So(err, ShouldBeNil)
		})

		Convey("A failed count books nothing", func() {
			f.upcomingErr = testutil.ErrDBUnexpected

			_, err := f.svc.CreateBooking(context.Background(), req)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(f.calls, ShouldBeEmpty)
		})

		Convey("A consultant who is no longer an admin cannot be booked", func() {
			f.users[consultantID].Admin = false

			_, err := f.svc.CreateBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrSlotNotAvailable)
			So(f.calls, ShouldResemble, []string{"get_slot"})
		})

		Convey("The consultation time is the slot date and start time in the schedule zone", func() {
			_, err := f.svc.CreateBooking(context.Background(), req)
			want := time.Date(f.slot.Date.Year(), f.slot.Date.Month(), f.slot.Date.Day(), 10, 0, 0, 0, f.svc.schedule.Location)

			So(err, ShouldBeNil)
			So(f.gotBooking.ScheduledAt.Equal(want), ShouldBeTrue)
		})
	})
}

func TestCreateBookingFailures(t *testing.T) {
	Convey("Given a booking request that cannot be completed", t, func() {
		f := newBookingFixture()
		req := bookingRequest()

		Convey("When the slot does not exist", func() {
			f.getSlotErr = consultationsdomain.ErrSlotNotFound
			id, err := f.svc.CreateBooking(context.Background(), req)

			So(id, ShouldBeEmpty)
			So(err, ShouldWrap, consultationsdomain.ErrSlotNotFound)
			So(f.calls, ShouldResemble, []string{"get_slot"})
		})

		Convey("When the slot is not available", func() {
			f.slot.Status = consultationsdomain.SlotStatusBooked
			_, err := f.svc.CreateBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrSlotNotAvailable)
			So(f.calls, ShouldResemble, []string{"get_slot"})
		})

		Convey("When the slot has a malformed start time", func() {
			f.slot.StartTime = "10:00:00"
			_, err := f.svc.CreateBooking(context.Background(), req)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "slot.StartsAt")
			So(f.calls, ShouldResemble, []string{"get_slot"})
		})

		Convey("When the slot is in the past, nothing is booked", func() {
			f.slot.Date = time.Now().AddDate(0, 0, -1)
			_, err := f.svc.CreateBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrSlotNotAvailable)
			So(f.calls, ShouldResemble, []string{"get_slot"})
		})

		Convey("When the slot starts sooner than the minimum notice", func() {
			soon := time.Now().In(f.svc.schedule.Location).Add(consultationsdomain.BookingMinNotice / 2)
			f.slot.Date = time.Date(soon.Year(), soon.Month(), soon.Day(), 0, 0, 0, 0, time.UTC)
			f.slot.StartTime = soon.Format("15:04")
			_, err := f.svc.CreateBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrSlotNotAvailable)
			So(f.calls, ShouldResemble, []string{"get_slot"})
		})

		Convey("When the slot is taken between the read and the update", func() {
			f.scheduleErr = consultationsdomain.ErrSlotNotAvailable
			_, err := f.svc.CreateBooking(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrSlotNotAvailable)
			So(f.calls, ShouldResemble, []string{"get_slot", "book_slot"})
		})

		Convey("When storing the brief fails", func() {
			f.createBriefErr = testutil.ErrDBUnexpected
			_, err := f.svc.CreateBooking(context.Background(), req)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "service.CreateBooking")
			So(f.calls, ShouldResemble, []string{"get_slot", "book_slot", "create_brief"})
		})

		Convey("When storing the booking fails", func() {
			f.createBookErr = testutil.ErrDBUnexpected
			id, err := f.svc.CreateBooking(context.Background(), req)

			So(id, ShouldBeEmpty)
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "service.CreateBooking")
		})
	})
}

func TestCreateBookingSlotDuration(t *testing.T) {
	Convey("Given a free slot", t, func() {
		f := newBookingFixture()

		Convey("When the slot has a negative duration, creating fails with the cause", func() {
			f.slot.DurationMinutes = -30
			_, err := f.svc.CreateBooking(context.Background(), bookingRequest())

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "negative duration")
		})
	})
}
