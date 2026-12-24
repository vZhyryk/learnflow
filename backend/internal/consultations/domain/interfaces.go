package consultationsdomain

import (
	"context"
	"encoding/json"
	auditdomain "learnflow_backend/internal/audit/domain"
	"learnflow_backend/internal/shared/pagination"
	"time"
)

// Transactor executes a function within a database transaction.
type Transactor interface {
	InTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

// AdminActionRepository persists the admin audit trail.
type AdminActionRepository interface {
	CreateAdminAction(ctx context.Context, action *auditdomain.AdminAction) error
}

// ActivityRecorder writes a user's action to the activity log; it joins the transaction carried by ctx.
type ActivityRecorder interface {
	InsertLog(ctx context.Context, userID *string, eventType, resourceType, resourceID string, metadata json.RawMessage) error
}

// SlotRepository persists consultation slots.
type SlotRepository interface {
	// GetAvailableSlots and GetAllSlots list the range; a non-nil consultantID narrows it to one consultant.
	// notBefore is wall-clock time in the schedule's time zone; earlier slots cannot be booked any more.
	GetAvailableSlots(ctx context.Context, from, to, notBefore time.Time, consultantID *string) ([]*PublicSlot, int, error)
	GetAllSlots(ctx context.Context, from, to time.Time, consultantID *string) ([]*Slot, int, error)
	UpdateSlotsStatus(ctx context.Context, ids []string, status SlotStatus, updatedBy string) error
	GetSlotsByIDsForUpdate(ctx context.Context, ids []string) ([]*Slot, error)
	// CreateSlotsIfMissing inserts one slot per (dates[i], starts[i]) pair for the consultant and skips existing ones.
	CreateSlotsIfMissing(ctx context.Context, consultantID string, dates []time.Time, starts []string, durationMinutes int) error
	// GetConsultants returns the active admins, who conduct consultations.
	GetConsultants(ctx context.Context) ([]*User, error)
	GetSlotByID(ctx context.Context, id string) (*Slot, error)
	ScheduleBookSlot(ctx context.Context, id string, updatedBy string) error
	FreeSlot(ctx context.Context, id, updatedBy string) (*Slot, error)
	GetUserByID(ctx context.Context, id string) (*User, error)
}

// Service is the consultations use-case layer.
type Service interface {
	GetAvailableSlots(ctx context.Context, slotRange SlotRange, consultantID *string) ([]*PublicSlot, int, error)
	GetAllSlots(ctx context.Context, slotRange SlotRange, consultantID *string) ([]*Slot, int, error)
	UpdateSlots(ctx context.Context, req UpdateSlotsRequest) (*UpdateSlotsResult, error)
	GenerateSlots(ctx context.Context) error
	GetConsultants(ctx context.Context) ([]*User, error)
	UpdateContextBrief(ctx context.Context, req UpdateBriefContextRequest) error
	AddNotesToBrief(ctx context.Context, req AddBriefNotesRequest) error
	CreateBooking(ctx context.Context, req CreateBookingRequest) (id string, err error)
	RescheduleBooking(ctx context.Context, req RescheduleBookingRequest) error
	ConfirmBooking(ctx context.Context, id, handledBy string) error
	CancelBookingByUser(ctx context.Context, id, userID string) error
	CancelBookingByAdmin(ctx context.Context, id, adminID string) error
	CompleteBooking(ctx context.Context, id, handledBy string) error
	GetUserBookings(ctx context.Context, userID string, params pagination.Params) ([]*UserBooking, int, error)
	GetAdminBookings(ctx context.Context, filters GetAdminBookingFilters, params pagination.Params) ([]*AdminBooking, int, error)
	AddNotesToBooking(ctx context.Context, req AddBookingNotesRequest) error
	SetNoShowBooking(ctx context.Context, id, adminID string) error
}

// BriefRepository persists consultation briefs.
type BriefRepository interface {
	CreateBrief(ctx context.Context, brief *Brief) (*Brief, error)
	UpdateContextBrief(ctx context.Context, brief Brief) error
	UpdateSlotBrief(ctx context.Context, briefID, userID, slotID string) error
	AddNotesToBrief(ctx context.Context, notes, id, adminID string) error
	GetBriefByID(ctx context.Context, briefID string) (*Brief, error)
}

// BookingRepository persists consultation bookings.
type BookingRepository interface {
	CreateBooking(ctx context.Context, booking *Booking) (*Booking, error)
	// LockAndCountUpcomingBookings serializes the user's bookings until the transaction ends and counts the live future ones.
	LockAndCountUpcomingBookings(ctx context.Context, userID string) (int, error)
	UpdateBookingSlot(ctx context.Context, id, slotID string, scheduledAt time.Time) error
	ConfirmBooking(ctx context.Context, id, handledBy string) error
	CancelBookingByUser(ctx context.Context, id, userID string) error
	CancelBookingByAdmin(ctx context.Context, id, adminID string) error
	CompleteBooking(ctx context.Context, id, handledBy string) error
	GetUserBookings(ctx context.Context, userID string, params pagination.Params) ([]*UserBooking, int, error)
	GetAdminBookings(ctx context.Context, filters GetAdminBookingFilters, params pagination.Params) ([]*AdminBooking, int, error)
	AddNotesToBooking(ctx context.Context, notes, id string) error
	GetBookingByIDByUser(ctx context.Context, id, userID string) (*Booking, error)
	GetBookingByIDByAdmin(ctx context.Context, id, adminID string) (*Booking, error)
	GetBookingByBriefID(ctx context.Context, briefID string) (*Booking, error)
	SetNoShowBooking(ctx context.Context, id, adminID string) error
	// ReplaceReminders drops the booking's pending reminders and plans the given ones for the client and the consultant.
	ReplaceReminders(ctx context.Context, bookingID, clientID, consultantID string, plans []ReminderPlan) error
	// CancelBooking cancels a live booking whoever owns it, for cancellations the system makes itself.
	CancelBooking(ctx context.Context, id string) error
	// GetUpcomingBookingsOfUser locks and returns the live future bookings where the user is the client or the consultant.
	GetUpcomingBookingsOfUser(ctx context.Context, userID string) ([]*Booking, error)
	// GetUnconfirmedBookings locks and returns bookings nobody confirmed for UnconfirmedBookingTTL.
	GetUnconfirmedBookings(ctx context.Context, olderThan time.Time) ([]*Booking, error)
	// CancelReminders drops the booking's pending reminders.
	CancelReminders(ctx context.Context, bookingID string) error
}
