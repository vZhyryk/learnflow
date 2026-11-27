package consultationsdomain_test

import (
	"strings"
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
)

const bookingID1 = "44444444-4444-4444-8444-444444444444"

func TestBookingStatusIsValid(t *testing.T) {
	Convey("Given booking statuses", t, func() {
		Convey("When the status is known", func() {
			for _, status := range []consultationsdomain.BookingStatus{
				consultationsdomain.CreatedBookingStatus,
				consultationsdomain.ConfirmedBookingStatus,
				consultationsdomain.CancelledBookingStatus,
				consultationsdomain.CompletedBookingStatus,
				consultationsdomain.NoShowBookingStatus,
			} {
				So(status.IsValid(), ShouldBeTrue)
			}
		})

		Convey("When the status is unknown or dropped", func() {
			So(consultationsdomain.BookingStatus("rescheduled").IsValid(), ShouldBeFalse)
			So(consultationsdomain.BookingStatus("").IsValid(), ShouldBeFalse)
		})
	})
}

func TestBookingCanReschedule(t *testing.T) {
	Convey("Given a booking and the current time", t, func() {
		now := time.Date(2031, 5, 1, 9, 0, 0, 0, time.UTC)
		startsIn := now.Add

		Convey("When a live booking starts exactly at the notice limit", func() {
			for _, status := range []consultationsdomain.BookingStatus{consultationsdomain.CreatedBookingStatus, consultationsdomain.ConfirmedBookingStatus} {
				b := &consultationsdomain.Booking{Status: status, ScheduledAt: startsIn(consultationsdomain.RescheduleMinNotice)}

				So(b.CanReschedule(now), ShouldBeTrue)
			}
		})

		Convey("When the booking starts sooner than the notice limit", func() {
			b := &consultationsdomain.Booking{Status: consultationsdomain.ConfirmedBookingStatus, ScheduledAt: startsIn(consultationsdomain.RescheduleMinNotice - time.Minute)}

			So(b.CanReschedule(now), ShouldBeFalse)
		})

		Convey("When the booking has no scheduled time", func() {
			b := &consultationsdomain.Booking{Status: consultationsdomain.CreatedBookingStatus}

			So(b.CanReschedule(now), ShouldBeFalse)
		})

		Convey("When the booking is closed", func() {
			for _, status := range []consultationsdomain.BookingStatus{
				consultationsdomain.CancelledBookingStatus,
				consultationsdomain.CompletedBookingStatus,
				consultationsdomain.NoShowBookingStatus,
			} {
				b := &consultationsdomain.Booking{Status: status, ScheduledAt: startsIn(7 * 24 * time.Hour)}

				So(b.CanReschedule(now), ShouldBeFalse)
			}
		})
	})
}

func TestBookingCanCancel(t *testing.T) {
	Convey("Given a booking and the current time", t, func() {
		now := time.Date(2031, 5, 1, 9, 0, 0, 0, time.UTC)

		Convey("When a live booking starts exactly at the notice limit", func() {
			for _, status := range []consultationsdomain.BookingStatus{consultationsdomain.CreatedBookingStatus, consultationsdomain.ConfirmedBookingStatus} {
				b := &consultationsdomain.Booking{Status: status, ScheduledAt: now.Add(consultationsdomain.CancelMinNotice)}

				So(b.IsLive(), ShouldBeTrue)
				So(b.CanCancel(now), ShouldBeTrue)
			}
		})

		Convey("When the booking starts sooner than the notice limit or is already past", func() {
			soon := &consultationsdomain.Booking{Status: consultationsdomain.ConfirmedBookingStatus, ScheduledAt: now.Add(consultationsdomain.CancelMinNotice - time.Minute)}
			past := &consultationsdomain.Booking{Status: consultationsdomain.ConfirmedBookingStatus, ScheduledAt: now.Add(-time.Hour)}

			So(soon.CanCancel(now), ShouldBeFalse)
			So(past.CanCancel(now), ShouldBeFalse)
		})

		Convey("When the booking is closed", func() {
			for _, status := range []consultationsdomain.BookingStatus{consultationsdomain.CancelledBookingStatus, consultationsdomain.CompletedBookingStatus, consultationsdomain.NoShowBookingStatus} {
				b := &consultationsdomain.Booking{Status: status, ScheduledAt: now.Add(7 * 24 * time.Hour)}

				So(b.IsLive(), ShouldBeFalse)
				So(b.CanCancel(now), ShouldBeFalse)
			}
		})
	})
}

func TestRescheduleBookingRequestValidate(t *testing.T) {
	Convey("Given a reschedule booking request", t, func() {
		valid := func() *consultationsdomain.RescheduleBookingRequest {
			return &consultationsdomain.RescheduleBookingRequest{BookingID: bookingID1, UserID: userID1, SlotID: slotID1}
		}

		Convey("When it is valid", func() {
			So(valid().Validate(), ShouldBeNil)
		})

		Convey("When the booking ID is invalid", func() {
			req := valid()
			req.BookingID = "x"

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidBookingID)
		})

		Convey("When the user ID is invalid", func() {
			req := valid()
			req.UserID = ""

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidUserID)
		})

		Convey("When the slot ID is invalid", func() {
			req := valid()
			req.SlotID = "x"

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidSlotID)
		})
	})
}

func validCreateBookingRequest() *consultationsdomain.CreateBookingRequest {
	goalType, goal, briefContext := validBriefContent()

	return &consultationsdomain.CreateBookingRequest{
		UserID: userID1, SlotID: slotID1, GoalType: goalType, Goal: goal, Context: briefContext,
	}
}

func TestCreateBookingRequestValidate(t *testing.T) {
	Convey("Given a create booking request", t, func() {
		Convey("When it is valid", func() {
			So(validCreateBookingRequest().Validate(), ShouldBeNil)
		})

		Convey("When the user ID is invalid", func() {
			req := validCreateBookingRequest()
			req.UserID = "x"

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidUserID)
		})

		Convey("When the slot ID is invalid", func() {
			req := validCreateBookingRequest()
			req.SlotID = "x"

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidSlotID)
		})

		assertBriefContentValidation(func(goalType consultationsdomain.BriefGoal, goal, briefContext string) error {
			req := validCreateBookingRequest()
			req.GoalType, req.Goal, req.Context = goalType, goal, briefContext

			return req.Validate()
		})
	})
}

func TestCreateBookingRequestNormalizeAndBuild(t *testing.T) {
	Convey("Given a request with surrounding whitespace", t, func() {
		req := validCreateBookingRequest()
		req.Goal = "  " + req.Goal + "\n"
		req.Context = "\t" + req.Context + " "
		req.Normalize()

		Convey("Normalize trims the goal and context", func() {
			So(req.Goal, ShouldEqual, strings.Repeat("g", consultationsdomain.MinBriefGoalLength))
			So(req.Context, ShouldEqual, strings.Repeat("c", consultationsdomain.MinBriefContextLength))
		})

		Convey("GetBrief copies the content onto the given slot", func() {
			brief := req.GetBrief(slotID1)

			So(brief.UserID, ShouldEqual, userID1)
			So(brief.SlotID, ShouldEqual, slotID1)
			So(brief.GoalType, ShouldEqual, consultationsdomain.AnalyzeSituationBriefGoal)
			So(brief.Goal, ShouldEqual, req.Goal)
			So(brief.Context, ShouldEqual, req.Context)
		})

		Convey("GetBooking links the brief and the consultation time", func() {
			startsAt := time.Date(2031, 5, 1, 9, 0, 0, 0, time.UTC)
			booking := req.GetBooking(briefID1, startsAt)

			So(booking.BriefID, ShouldEqual, briefID1)
			So(booking.UserID, ShouldEqual, userID1)
			So(booking.SlotID, ShouldEqual, slotID1)
			So(booking.PaymentID, ShouldBeNil)
			So(booking.ScheduledAt.Equal(startsAt), ShouldBeTrue)
		})
	})
}

func TestUpdateBookingSlotRequestValidate(t *testing.T) {
	Convey("Given an update booking slot request", t, func() {
		valid := func() *consultationsdomain.UpdateBookingSlotRequest {
			return &consultationsdomain.UpdateBookingSlotRequest{BookingID: bookingID1, SlotID: slotID1, ScheduledAt: time.Date(2031, 5, 1, 9, 0, 0, 0, time.UTC)}
		}

		Convey("When it is valid", func() {
			So(valid().Validate(), ShouldBeNil)
		})

		Convey("When the booking ID is invalid", func() {
			req := valid()
			req.BookingID = "x"

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidBookingID)
		})

		Convey("When the slot ID is invalid", func() {
			req := valid()
			req.SlotID = "x"

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidSlotID)
		})

		Convey("When the scheduled time is not set", func() {
			req := valid()
			req.ScheduledAt = time.Time{}

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidScheduledAt)
		})
	})
}

func TestBookingActionRequestValidate(t *testing.T) {
	Convey("Given a booking action request", t, func() {
		Convey("When it is valid", func() {
			So((&consultationsdomain.BookingActionRequest{BookingID: bookingID1, AdminUserID: userID1}).Validate(), ShouldBeNil)
		})

		Convey("When the booking ID is invalid", func() {
			So((&consultationsdomain.BookingActionRequest{BookingID: "x", AdminUserID: userID1}).Validate(), ShouldEqual, consultationsdomain.ErrInvalidBookingID)
		})

		Convey("When the admin ID is invalid", func() {
			So((&consultationsdomain.BookingActionRequest{BookingID: bookingID1, AdminUserID: ""}).Validate(), ShouldEqual, consultationsdomain.ErrInvalidUserID)
		})
	})
}

func TestGetAdminBookingFiltersValidate(t *testing.T) {
	Convey("Given admin booking filters", t, func() {
		Convey("When no consultant is set", func() {
			So((&consultationsdomain.GetAdminBookingFilters{}).Validate(), ShouldBeNil)
		})

		Convey("When the consultant is a valid UUID", func() {
			consultant := userID1

			So((&consultationsdomain.GetAdminBookingFilters{ConsultantID: &consultant}).Validate(), ShouldBeNil)
		})

		Convey("When the consultant is not a UUID", func() {
			consultant := "x"

			So((&consultationsdomain.GetAdminBookingFilters{ConsultantID: &consultant}).Validate(), ShouldEqual, consultationsdomain.ErrInvalidConsultant)
		})
	})
}

func TestAddBookingNotesRequestNormalize(t *testing.T) {
	Convey("Given notes with surrounding whitespace", t, func() {
		req := consultationsdomain.AddBookingNotesRequest{Notes: "  call at noon \n"}

		Convey("When it is normalized, the notes are trimmed", func() {
			req.Normalize()

			So(req.Notes, ShouldEqual, "call at noon")
		})
	})
}

func TestAddBookingNotesRequestValidate(t *testing.T) {
	Convey("Given an add booking notes request", t, func() {
		valid := func() *consultationsdomain.AddBookingNotesRequest {
			return &consultationsdomain.AddBookingNotesRequest{BookingID: bookingID1, AdminUserID: userID1, Notes: "call at noon"}
		}

		Convey("When it is valid", func() {
			So(valid().Validate(), ShouldBeNil)
		})

		Convey("When the booking ID is invalid", func() {
			req := valid()
			req.BookingID = "x"

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidBookingID)
		})

		Convey("When the admin ID is invalid", func() {
			req := valid()
			req.AdminUserID = ""

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidUserID)
		})

		Convey("When the notes are empty or only whitespace", func() {
			for _, notes := range []string{"", " \t\n "} {
				req := valid()
				req.Notes = notes

				So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidReviewNotes)
			}
		})

		Convey("When the notes are exactly at the limit", func() {
			req := valid()
			req.Notes = strings.Repeat("n", consultationsdomain.MaxBriefNotesLength)

			So(req.Validate(), ShouldBeNil)
		})

		Convey("When the notes exceed the limit, whitespace around them not counted", func() {
			req := valid()
			req.Notes = "  " + strings.Repeat("n", consultationsdomain.MaxBriefNotesLength+1) + "  "

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidReviewNotes)
		})
	})
}
