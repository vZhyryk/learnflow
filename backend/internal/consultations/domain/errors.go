package consultationsdomain

import "errors"

// Validation errors of request input.
var (
	ErrInvalidSlotStatus  = errors.New("invalid slot status")
	ErrInvalidSlotID      = errors.New("invalid slot ID")
	ErrInvalidUserID      = errors.New("invalid user ID")
	ErrInvalidBookingID   = errors.New("invalid booking ID")
	ErrInvalidBriefID     = errors.New("invalid brief ID")
	ErrInvalidPaymentID   = errors.New("invalid payment ID")
	ErrInvalidConsultant  = errors.New("invalid consultant ID")
	ErrInvalidGoalType    = errors.New("invalid goal type")
	ErrInvalidGoal        = errors.New("invalid goal")
	ErrInvalidContext     = errors.New("invalid context")
	ErrInvalidReviewNotes = errors.New("invalid review notes")
	ErrInvalidScheduledAt = errors.New("invalid scheduled time")
	ErrInvalidDateRange   = errors.New("invalid date range")
	ErrDateRangeTooLong   = errors.New("date range is too long")
	ErrDuplicateSlotID    = errors.New("duplicate slot ID")
	ErrEmptySlotUpdate    = errors.New("no slots provided")
	ErrTooManySlots       = errors.New("too many slots in one request")
)

// Errors about the state of slots and bookings.
var (
	ErrSlotNotFound     = errors.New("slot not found")
	ErrUserNotFound     = errors.New("user not found")
	ErrSlotNotAvailable = errors.New("slot is not available")
	// ErrBookedSlotNotBooked means a live booking points at a slot that is not booked: broken data, not a client error.
	ErrBookedSlotNotBooked = errors.New("slot of a live booking is not booked")

	ErrBriefIsUsed         = errors.New("brief is used in another booking")
	ErrBriefNotFound       = errors.New("brief not found")
	ErrBookingNotFound     = errors.New("booking not found")
	ErrBookingInvalidState = errors.New("booking state does not allow this action")

	ErrCanceledBooking         = errors.New("booking has been canceled")
	ErrBookingNotEditable      = errors.New("booking can no longer be edited")
	ErrBookingNotReschedulable = errors.New("booking cannot be rescheduled")
	ErrRescheduleTooLate       = errors.New("booking starts too soon to be rescheduled")
	ErrCancelTooLate           = errors.New("booking starts too soon to be cancelled")
	ErrSameSlot                = errors.New("new slot equals the current slot")

	ErrConsultationNotFinished = errors.New("consultation is not finished yet")
)
