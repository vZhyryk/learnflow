package consultationsdomain

import (
	"learnflow_backend/internal/shared/validator"
	"strings"
	"time"
	"unicode/utf8"
)

// BookingStatus is the lifecycle state of a booking; it matches consultation_bookings_status_check.
type BookingStatus string

// Booking statuses.
const (
	CreatedBookingStatus   BookingStatus = "created"
	ConfirmedBookingStatus BookingStatus = "confirmed"
	CancelledBookingStatus BookingStatus = "cancelled"
	CompletedBookingStatus BookingStatus = "completed"
	NoShowBookingStatus    BookingStatus = "no_show"
)

// BookingMinNotice is how long before a slot starts it can still be booked.
const BookingMinNotice = 2 * time.Hour

// RescheduleMinNotice is how long before the consultation a client can still move it to another slot.
const RescheduleMinNotice = 48 * time.Hour

// CancelMinNotice is how long before the consultation a client can still cancel it.
const CancelMinNotice = 48 * time.Hour

// Booking is a client's consultation in one slot; a reschedule moves the same booking to another slot.
type Booking struct {
	ID              string        `json:"id"`
	BriefID         string        `json:"brief_id"`
	UserID          string        `json:"user_id"`
	SlotID          string        `json:"slot_id"`
	PaymentID       *string       `json:"payment_id"`
	Status          BookingStatus `json:"status"`
	ScheduledAt     time.Time     `json:"scheduled_at"`
	ConfirmedAt     *time.Time    `json:"confirmed_at"`
	CancelledAt     *time.Time    `json:"cancelled_at"`
	CompletedAt     *time.Time    `json:"completed_at"`
	HandledByUserID *string       `json:"handled_by_user_id"`
	Notes           *string       `json:"notes"`
	CreatedAt       time.Time     `json:"created_at"`
	UpdatedAt       time.Time     `json:"updated_at"`
}

// UserBooking is one row of a client's booking list: the booking with its brief, slot and consultant name.
// The consultant name fields are empty when the profile is not filled in.
type UserBooking struct {
	ID                    string        `json:"id"`
	Status                BookingStatus `json:"status"`
	ScheduledAt           *time.Time    `json:"scheduled_at"`
	ConfirmedAt           *time.Time    `json:"confirmed_at"`
	CreatedAt             time.Time     `json:"created_at"`
	GoalType              BriefGoal     `json:"goal_type"`
	Goal                  string        `json:"goal"`
	Context               string        `json:"context"`
	Date                  time.Time     `json:"date"`
	StartTime             string        `json:"start_time"`
	DurationMinutes       int           `json:"duration_minutes"`
	ConsultantFirstName   string        `json:"consultant_first_name"`
	ConsultantLastName    string        `json:"consultant_last_name"`
	ConsultantAvatarURL   *string       `json:"consultant_avatar_url"`
	ConsultantPhoneNumber string        `json:"consultant_phone_number"`
	ConsultantEmail       string        `json:"consultant_email"`
}

// AdminBooking is one row of the admin booking list: the booking with its brief, slot and the client's contact data.
type AdminBooking struct {
	ID              string        `json:"id"`
	Status          BookingStatus `json:"status"`
	ScheduledAt     *time.Time    `json:"scheduled_at"`
	ConfirmedAt     *time.Time    `json:"confirmed_at"`
	CreatedAt       time.Time     `json:"created_at"`
	GoalType        BriefGoal     `json:"goal_type"`
	Goal            string        `json:"goal"`
	Context         string        `json:"context"`
	Date            time.Time     `json:"date"`
	StartTime       string        `json:"start_time"`
	DurationMinutes int           `json:"duration_minutes"`
	BookingNotes    string        `json:"booking_notes"`
	BriefNotes      string        `json:"brief_notes"`
	UserFirstName   string        `json:"user_first_name"`
	UserLastName    string        `json:"user_last_name"`
	UserBirthDate   *time.Time    `json:"user_birth_date"`
	UserAvatarURL   *string       `json:"user_avatar_url"`
	UserPhoneNumber string        `json:"user_phone_number"`
	UserEmail       string        `json:"user_email"`
}

// IsValid reports whether the status is one of the known booking statuses.
func (st BookingStatus) IsValid() bool {
	switch st {
	case
		CreatedBookingStatus,
		ConfirmedBookingStatus,
		CancelledBookingStatus,
		CompletedBookingStatus,
		NoShowBookingStatus:
		return true
	default:
		return false
	}
}

// IsLive reports whether the booking is still active: created or confirmed.
func (b *Booking) IsLive() bool {
	return b.Status == CreatedBookingStatus || b.Status == ConfirmedBookingStatus
}

// CanCancel reports whether the client may still cancel the booking: it is live and starts at least CancelMinNotice from now.
func (b *Booking) CanCancel(now time.Time) bool {
	return b.IsLive() && b.ScheduledAt.Sub(now) >= CancelMinNotice
}

// CanReschedule reports whether the client may still move the booking: it is live and starts at least RescheduleMinNotice from now.
func (b *Booking) CanReschedule(now time.Time) bool {
	return b.IsLive() && b.ScheduledAt.Sub(now) >= RescheduleMinNotice
}

// RescheduleBookingRequest asks to move a booking to SlotID; BookingID comes from the path, UserID from the session.
type RescheduleBookingRequest struct {
	BookingID string `json:"-"`
	UserID    string `json:"-"`
	SlotID    string `json:"slot_id"`
}

// Validate checks the booking, user and new slot IDs.
func (req *RescheduleBookingRequest) Validate() error {
	if !validator.IsValidUUID(req.BookingID) {
		return ErrInvalidBookingID
	}

	if !validator.IsValidUUID(req.UserID) {
		return ErrInvalidUserID
	}

	if !validator.IsValidUUID(req.SlotID) {
		return ErrInvalidSlotID
	}
	return nil
}

// CreateBookingRequest books SlotID and stores the client's brief in one step; UserID comes from the session.
// The booking has no payment until payments exist.
type CreateBookingRequest struct {
	UserID   string    `json:"-"`
	SlotID   string    `json:"slot_id"`
	GoalType BriefGoal `json:"goal_type"`
	Goal     string    `json:"goal"`
	Context  string    `json:"context"`
}

// GetBrief builds the Brief to persist for the given slot.
func (req *CreateBookingRequest) GetBrief(slotID string) *Brief {
	return &Brief{
		UserID:   req.UserID,
		SlotID:   slotID,
		GoalType: req.GoalType,
		Goal:     req.Goal,
		Context:  req.Context,
	}
}

// GetBooking builds the Booking to persist for the given brief and consultation time.
func (req *CreateBookingRequest) GetBooking(briefID string, scheduledAt time.Time) *Booking {
	return &Booking{
		UserID:      req.UserID,
		SlotID:      req.SlotID,
		BriefID:     briefID,
		ScheduledAt: scheduledAt,
	}
}

// Normalize trims the goal and context, so the stored text matches what Validate measured.
func (req *CreateBookingRequest) Normalize() {
	req.Goal = strings.TrimSpace(req.Goal)
	req.Context = strings.TrimSpace(req.Context)
}

// Validate checks the IDs, the goal type and the length of the goal and context.
func (req *CreateBookingRequest) Validate() error {
	if !validator.IsValidUUID(req.UserID) {
		return ErrInvalidUserID
	}

	if !validator.IsValidUUID(req.SlotID) {
		return ErrInvalidSlotID
	}

	return validateBriefContent(req.GoalType, req.Goal, req.Context)
}

// UpdateBookingSlotRequest moves a booking to SlotID and refreshes its consultation time; it is built by the reschedule use cases.
type UpdateBookingSlotRequest struct {
	BookingID   string    `json:"-"`
	SlotID      string    `json:"slot_id"`
	ScheduledAt time.Time `json:"scheduled_at"`
}

// Validate checks the IDs and that the consultation time is set.
func (req *UpdateBookingSlotRequest) Validate() error {
	if !validator.IsValidUUID(req.BookingID) {
		return ErrInvalidBookingID
	}

	if !validator.IsValidUUID(req.SlotID) {
		return ErrInvalidSlotID
	}

	if req.ScheduledAt.IsZero() {
		return ErrInvalidScheduledAt
	}
	return nil
}

// BookingActionRequest confirms, cancels or completes a booking; BookingID comes from the path, AdminUserID from the session.
type BookingActionRequest struct {
	BookingID   string `json:"-"`
	AdminUserID string `json:"-"`
}

// Validate checks the booking and admin IDs.
func (req *BookingActionRequest) Validate() error {
	if !validator.IsValidUUID(req.BookingID) {
		return ErrInvalidBookingID
	}

	if !validator.IsValidUUID(req.AdminUserID) {
		return ErrInvalidUserID
	}
	return nil
}

// GetAdminBookingFilters narrows the admin booking list; a nil field applies no filter, a non-nil one
// selects the bookings whose slot belongs to ConsultantID, whose confirmed/cancelled time is (not) set or that are (not) in the completed status (a no_show is not completed).
type GetAdminBookingFilters struct {
	// ConsultantID narrows the list to one consultant; the own-slots list always sets it to the session admin.
	ConsultantID           *string `json:"consultant_id"`
	IsConfirmedFilterAdded *bool   `json:"confirmed_at"`
	IsCanceledFilterAdded  *bool   `json:"cancelled_at"`
	IsCompletedFilterAdded *bool   `json:"completed_at"`
}

// Validate checks ConsultantID when it is set.
func (req *GetAdminBookingFilters) Validate() error {
	if req.ConsultantID != nil && !validator.IsValidUUID(*req.ConsultantID) {
		return ErrInvalidConsultant
	}
	return nil
}

// AddBookingNotesRequest sets the admin's notes on a booking; BookingID comes from the path, AdminUserID from the session.
type AddBookingNotesRequest struct {
	BookingID   string `json:"-"`
	AdminUserID string `json:"-"`
	Notes       string `json:"notes"`
}

// Normalize trims the notes, so the stored text matches what Validate measured.
func (req *AddBookingNotesRequest) Normalize() {
	req.Notes = strings.TrimSpace(req.Notes)
}

// Validate checks the IDs and that the notes are not empty and not longer than MaxBriefNotesLength.
func (req *AddBookingNotesRequest) Validate() error {
	if !validator.IsValidUUID(req.BookingID) {
		return ErrInvalidBookingID
	}

	if !validator.IsValidUUID(req.AdminUserID) {
		return ErrInvalidUserID
	}

	length := utf8.RuneCountInString(strings.TrimSpace(req.Notes))
	if length == 0 || length > MaxBriefNotesLength {
		return ErrInvalidReviewNotes
	}
	return nil
}
