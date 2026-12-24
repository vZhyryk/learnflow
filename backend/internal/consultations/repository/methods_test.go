package consultationsrepository

import (
	"context"
	"strconv"
	"testing"
	"time"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"
)

func TestCreateBrief(t *testing.T) {
	brief := fakeBrief()

	testutil.TestQueryRowMethod(t, "CreateBrief", brief, fakeBriefScan,
		func(runner *testutil.MockQueryRunner) func(context.Context) (*consultationsdomain.Brief, error) {
			return func(ctx context.Context) (*consultationsdomain.Brief, error) {
				return newTestRepo(runner).CreateBrief(ctx, brief)
			}
		},
		[]any{brief.UserID, brief.SlotID, brief.GoalType, brief.Goal, brief.Context}, nil)
}

func TestCreateBooking(t *testing.T) {
	booking := fakeBooking()

	testutil.TestQueryRowMethod(t, "CreateBooking", booking, fakeBookingScan,
		func(runner *testutil.MockQueryRunner) func(context.Context) (*consultationsdomain.Booking, error) {
			return func(ctx context.Context) (*consultationsdomain.Booking, error) {
				return newTestRepo(runner).CreateBooking(ctx, booking)
			}
		},
		[]any{booking.BriefID, booking.UserID, booking.SlotID, booking.ScheduledAt}, nil)
}

func TestGetSlotByID(t *testing.T) {
	slot := fakeSlot(3)

	testutil.TestQueryRowMethod(t, "GetSlotByID", slot, fakeSlotScan,
		func(runner *testutil.MockQueryRunner) func(context.Context) (*consultationsdomain.Slot, error) {
			return func(ctx context.Context) (*consultationsdomain.Slot, error) {
				return newTestRepo(runner).GetSlotByID(ctx, slot.ID)
			}
		},
		[]any{slot.ID}, consultationsdomain.ErrSlotNotFound)
}

func TestGetUserByID(t *testing.T) {
	user := fakeConsultant(5)
	user.Email = "anna5@example.com"
	user.Active = true
	user.Admin = true

	testutil.TestQueryRowMethod(t, "GetUserByID", user, fakeUserScan,
		func(runner *testutil.MockQueryRunner) func(context.Context) (*consultationsdomain.User, error) {
			return func(ctx context.Context) (*consultationsdomain.User, error) {
				return newTestRepo(runner).GetUserByID(ctx, user.ID)
			}
		},
		[]any{user.ID}, consultationsdomain.ErrUserNotFound)
}

func TestUpdateContextBrief(t *testing.T) {
	testutil.TestExecMethodArgOrder(t, "UpdateContextBrief", func(runner *testutil.MockQueryRunner) func(context.Context, string, string) error {
		return func(ctx context.Context, id, userID string) error {
			brief := *fakeBrief()
			brief.ID, brief.UserID = id, userID

			return newTestRepo(runner).UpdateContextBrief(ctx, brief)
		}
	}, consultationsdomain.ErrBriefNotFound)
}

func TestUpdateSlotBrief(t *testing.T) {
	testutil.TestExecMethodArgOrder(t, "UpdateSlotBrief", func(runner *testutil.MockQueryRunner) func(context.Context, string, string) error {
		return func(ctx context.Context, briefID, userID string) error {
			return newTestRepo(runner).UpdateSlotBrief(ctx, briefID, userID, "slot-2")
		}
	}, consultationsdomain.ErrBriefNotFound)
}

func TestAddNotesToBrief(t *testing.T) {
	testutil.TestExecMethodArgOrder(t, "AddNotesToBrief", func(runner *testutil.MockQueryRunner) func(context.Context, string, string) error {
		return func(ctx context.Context, id, notes string) error {
			return newTestRepo(runner).AddNotesToBrief(ctx, notes, id, "admin-1")
		}
	}, consultationsdomain.ErrBriefNotFound)
}

func TestScheduleBookSlot(t *testing.T) {
	testutil.TestExecMethodArgOrder(t, "ScheduleBookSlot", func(runner *testutil.MockQueryRunner) func(context.Context, string, string) error {
		return newTestRepo(runner).ScheduleBookSlot
	}, consultationsdomain.ErrSlotNotAvailable)
}

func TestFreeSlot(t *testing.T) {
	slot := fakeSlot(4)

	testutil.TestQueryRowMethod(t, "FreeSlot", slot, fakeSlotScan,
		func(runner *testutil.MockQueryRunner) func(context.Context) (*consultationsdomain.Slot, error) {
			return func(ctx context.Context) (*consultationsdomain.Slot, error) {
				return newTestRepo(runner).FreeSlot(ctx, slot.ID, "admin-1")
			}
		},
		[]any{slot.ID, "admin-1"}, consultationsdomain.ErrSlotNotAvailable)
}

func TestConfirmBooking(t *testing.T) {
	testutil.TestExecMethodArgOrder(t, "ConfirmBooking", func(runner *testutil.MockQueryRunner) func(context.Context, string, string) error {
		return newTestRepo(runner).ConfirmBooking
	}, consultationsdomain.ErrBookingInvalidState)
}

func TestUpdateBookingSlot(t *testing.T) {
	testutil.TestExecMethodArgOrder(t, "UpdateBookingSlot", func(runner *testutil.MockQueryRunner) func(context.Context, string, string) error {
		return func(ctx context.Context, id, slotID string) error {
			return newTestRepo(runner).UpdateBookingSlot(ctx, id, slotID, time.Date(2031, 5, 1, 9, 0, 0, 0, time.UTC))
		}
	}, consultationsdomain.ErrBookingNotFound)
}

func fakeUserBooking(n int) *consultationsdomain.UserBooking {
	scheduledAt := time.Date(2031, 5, n, 9, 0, 0, 0, time.UTC)

	return &consultationsdomain.UserBooking{
		ID:                  "booking-" + strconv.Itoa(n),
		Status:              consultationsdomain.CreatedBookingStatus,
		ScheduledAt:         &scheduledAt,
		CreatedAt:           scheduledAt,
		GoalType:            consultationsdomain.AnalyzeSituationBriefGoal,
		Goal:                "understand what went wrong",
		Context:             "long context",
		Date:                time.Date(2031, 5, n, 0, 0, 0, 0, time.UTC),
		StartTime:           "09:00",
		DurationMinutes:     120,
		ConsultantFirstName: "Ada",
		ConsultantLastName:  "Lovelace",
		ConsultantEmail:     "ada@example.com",
	}
}

// fakeUserBookingScan simulates row.Scan in the column order of getUserBookingsSQL, matching scanUserBooking.
func fakeUserBookingScan(b *consultationsdomain.UserBooking) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[0], 0) = b.ID
		*testutil.CastEnum[consultationsdomain.BookingStatus](dest[1], 1) = b.Status
		*testutil.CastPtrTime(dest[2], 2) = b.ScheduledAt
		*testutil.CastPtrTime(dest[3], 3) = b.ConfirmedAt
		*testutil.CastTime(dest[4], 4) = b.CreatedAt
		*testutil.CastEnum[consultationsdomain.BriefGoal](dest[5], 5) = b.GoalType
		*testutil.CastStr(dest[6], 6) = b.Goal
		*testutil.CastStr(dest[7], 7) = b.Context
		*testutil.CastTime(dest[8], 8) = b.Date
		*testutil.CastStr(dest[9], 9) = b.StartTime
		*testutil.CastInt(dest[10], 10) = b.DurationMinutes
		*testutil.CastStr(dest[11], 11) = b.ConsultantFirstName
		*testutil.CastStr(dest[12], 12) = b.ConsultantLastName
		*testutil.CastPtrStr(dest[13], 13) = b.ConsultantAvatarURL
		*testutil.CastStr(dest[14], 14) = b.ConsultantPhoneNumber
		*testutil.CastStr(dest[15], 15) = b.ConsultantEmail

		return nil
	}
}

func TestGetUserBookings(t *testing.T) {
	testutil.TestCountListMethod(t, "GetUserBookings", func(runner *testutil.MockQueryRunner) func(context.Context, pagination.Params) ([]*consultationsdomain.UserBooking, int, error) {
		return func(ctx context.Context, params pagination.Params) ([]*consultationsdomain.UserBooking, int, error) {
			return newTestRepo(runner).GetUserBookings(ctx, "user-1", params)
		}
	}, fakeUserBooking, fakeUserBookingScan)
}

func TestCancelBookingByUser(t *testing.T) {
	testutil.TestExecMethodArgOrder(t, "CancelBookingByUser", func(runner *testutil.MockQueryRunner) func(context.Context, string, string) error {
		return newTestRepo(runner).CancelBookingByUser
	}, consultationsdomain.ErrBookingInvalidState)
}

func TestCancelBookingByAdmin(t *testing.T) {
	testutil.TestExecMethodArgOrder(t, "CancelBookingByAdmin", func(runner *testutil.MockQueryRunner) func(context.Context, string, string) error {
		return newTestRepo(runner).CancelBookingByAdmin
	}, consultationsdomain.ErrBookingInvalidState)
}

func TestCompleteBooking(t *testing.T) {
	testutil.TestExecMethodArgOrder(t, "CompleteBooking", func(runner *testutil.MockQueryRunner) func(context.Context, string, string) error {
		return newTestRepo(runner).CompleteBooking
	}, consultationsdomain.ErrBookingInvalidState)
}

func TestSetNoShowBooking(t *testing.T) {
	testutil.TestExecMethodArgOrder(t, "SetNoShowBooking", func(runner *testutil.MockQueryRunner) func(context.Context, string, string) error {
		return newTestRepo(runner).SetNoShowBooking
	}, consultationsdomain.ErrBookingInvalidState)
}

func TestAddNotesToBooking(t *testing.T) {
	testutil.TestExecMethodArgOrder(t, "AddNotesToBooking", func(runner *testutil.MockQueryRunner) func(context.Context, string, string) error {
		return func(ctx context.Context, id, notes string) error {
			return newTestRepo(runner).AddNotesToBooking(ctx, notes, id)
		}
	}, consultationsdomain.ErrBookingNotFound)
}

func TestGetBookingByIDByUser(t *testing.T) {
	booking := fakeBooking()

	testutil.TestQueryRowMethod(t, "GetBookingByIDByUser", booking, fakeBookingScan,
		func(runner *testutil.MockQueryRunner) func(context.Context) (*consultationsdomain.Booking, error) {
			return func(ctx context.Context) (*consultationsdomain.Booking, error) {
				return newTestRepo(runner).GetBookingByIDByUser(ctx, booking.ID, booking.UserID)
			}
		},
		[]any{booking.ID, booking.UserID}, consultationsdomain.ErrBookingNotFound)
}

func TestGetBookingByIDByAdmin(t *testing.T) {
	booking := fakeBooking()

	testutil.TestQueryRowMethod(t, "GetBookingByIDByAdmin", booking, fakeBookingScan,
		func(runner *testutil.MockQueryRunner) func(context.Context) (*consultationsdomain.Booking, error) {
			return func(ctx context.Context) (*consultationsdomain.Booking, error) {
				return newTestRepo(runner).GetBookingByIDByAdmin(ctx, booking.ID, "admin-1")
			}
		},
		[]any{booking.ID, "admin-1"}, consultationsdomain.ErrBookingNotFound)
}

func fakeAdminBooking(n int) *consultationsdomain.AdminBooking {
	scheduledAt := time.Date(2031, 5, n, 9, 0, 0, 0, time.UTC)
	birth := time.Date(1990, 1, 2, 0, 0, 0, 0, time.UTC)

	return &consultationsdomain.AdminBooking{
		ID:              "booking-" + strconv.Itoa(n),
		Status:          consultationsdomain.ConfirmedBookingStatus,
		ScheduledAt:     &scheduledAt,
		CreatedAt:       scheduledAt,
		GoalType:        consultationsdomain.AnalyzeSituationBriefGoal,
		Goal:            "understand what went wrong",
		Context:         "long context",
		Date:            time.Date(2031, 5, n, 0, 0, 0, 0, time.UTC),
		StartTime:       "09:00",
		DurationMinutes: 120,
		BookingNotes:    "booking note",
		BriefNotes:      "brief note",
		UserFirstName:   "Grace",
		UserLastName:    "Hopper",
		UserBirthDate:   &birth,
		UserPhoneNumber: "+48123456789",
		UserEmail:       "grace@example.com",
	}
}

// fakeAdminBookingScan simulates row.Scan in the column order of getAdminBookingsSQL, matching scanAdminBooking.
func fakeAdminBookingScan(b *consultationsdomain.AdminBooking) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[0], 0) = b.ID
		*testutil.CastEnum[consultationsdomain.BookingStatus](dest[1], 1) = b.Status
		*testutil.CastPtrTime(dest[2], 2) = b.ScheduledAt
		*testutil.CastPtrTime(dest[3], 3) = b.ConfirmedAt
		*testutil.CastTime(dest[4], 4) = b.CreatedAt
		*testutil.CastEnum[consultationsdomain.BriefGoal](dest[5], 5) = b.GoalType
		*testutil.CastStr(dest[6], 6) = b.Goal
		*testutil.CastStr(dest[7], 7) = b.Context
		*testutil.CastTime(dest[8], 8) = b.Date
		*testutil.CastStr(dest[9], 9) = b.StartTime
		*testutil.CastInt(dest[10], 10) = b.DurationMinutes
		*testutil.CastStr(dest[11], 11) = b.BookingNotes
		*testutil.CastStr(dest[12], 12) = b.BriefNotes
		*testutil.CastStr(dest[13], 13) = b.UserFirstName
		*testutil.CastStr(dest[14], 14) = b.UserLastName
		*testutil.CastPtrTime(dest[15], 15) = b.UserBirthDate
		*testutil.CastPtrStr(dest[16], 16) = b.UserAvatarURL
		*testutil.CastStr(dest[17], 17) = b.UserPhoneNumber
		*testutil.CastStr(dest[18], 18) = b.UserEmail

		return nil
	}
}

func TestGetAdminBookings(t *testing.T) {
	testutil.TestCountListMethod(t, "GetAdminBookings", func(runner *testutil.MockQueryRunner) func(context.Context, pagination.Params) ([]*consultationsdomain.AdminBooking, int, error) {
		return func(ctx context.Context, params pagination.Params) ([]*consultationsdomain.AdminBooking, int, error) {
			return newTestRepo(runner).GetAdminBookings(ctx, consultationsdomain.GetAdminBookingFilters{}, params)
		}
	}, fakeAdminBooking, fakeAdminBookingScan)
}

func TestGetBriefByID(t *testing.T) {
	brief := fakeBrief()

	testutil.TestQueryRowMethod(t, "GetBriefByID", brief, fakeBriefScan,
		func(runner *testutil.MockQueryRunner) func(context.Context) (*consultationsdomain.Brief, error) {
			return func(ctx context.Context) (*consultationsdomain.Brief, error) {
				return newTestRepo(runner).GetBriefByID(ctx, brief.ID)
			}
		},
		[]any{brief.ID}, consultationsdomain.ErrBriefNotFound)
}

func TestGetBookingByBriefID(t *testing.T) {
	booking := fakeBooking()

	testutil.TestQueryRowMethod(t, "GetBookingByBriefID", booking, fakeBookingScan,
		func(runner *testutil.MockQueryRunner) func(context.Context) (*consultationsdomain.Booking, error) {
			return func(ctx context.Context) (*consultationsdomain.Booking, error) {
				return newTestRepo(runner).GetBookingByBriefID(ctx, booking.BriefID)
			}
		},
		[]any{booking.BriefID}, consultationsdomain.ErrBookingNotFound)
}
