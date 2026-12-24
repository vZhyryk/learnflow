package consultationsrepository

import (
	"time"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"
)

func fakeBooking() *consultationsdomain.Booking {
	scheduledAt := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	now := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)

	return &consultationsdomain.Booking{
		ID:          "booking-1",
		BriefID:     "brief-1",
		UserID:      "user-1",
		SlotID:      "slot-1",
		Status:      consultationsdomain.CreatedBookingStatus,
		ScheduledAt: scheduledAt,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
}

// fakeBookingScan simulates row.Scan in the column order of bookingColumns, matching scanBooking.
func fakeBookingScan(booking *consultationsdomain.Booking) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[0], 0) = booking.ID
		*testutil.CastStr(dest[1], 1) = booking.BriefID
		*testutil.CastStr(dest[2], 2) = booking.UserID
		*testutil.CastStr(dest[3], 3) = booking.SlotID
		*testutil.CastPtrStr(dest[4], 4) = booking.PaymentID
		*testutil.CastEnum[consultationsdomain.BookingStatus](dest[5], 5) = booking.Status
		*testutil.CastTime(dest[6], 6) = booking.ScheduledAt
		*testutil.CastPtrTime(dest[7], 7) = booking.ConfirmedAt
		*testutil.CastPtrTime(dest[8], 8) = booking.CancelledAt
		*testutil.CastPtrTime(dest[9], 9) = booking.CompletedAt
		*testutil.CastPtrStr(dest[10], 10) = booking.HandledByUserID
		*testutil.CastPtrStr(dest[11], 11) = booking.Notes
		*testutil.CastTime(dest[12], 12) = booking.CreatedAt
		*testutil.CastTime(dest[13], 13) = booking.UpdatedAt

		return nil
	}
}
