package consultationsrepository

import (
	"context"
	"errors"
	"fmt"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/repository"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	bookingSlotUniqueIndex  = "idx_consultation_bookings_slot_id_active_unique"
	bookingBriefUniqueIndex = "idx_consultation_bookings_brief_id_unique"
)

// CreateBooking inserts a booking; its status defaults to created.
func (rep *Repository) CreateBooking(ctx context.Context, booking *consultationsdomain.Booking) (*consultationsdomain.Booking, error) {
	createdBooking, err := scanBooking(rep.QueryRunner(ctx).QueryRow(ctx, insertBookingSQL, booking.BriefID, booking.UserID, booking.SlotID, booking.ScheduledAt))
	if db.IsUniqueViolation(err, bookingSlotUniqueIndex) {
		return nil, consultationsdomain.ErrSlotNotAvailable
	}

	if db.IsUniqueViolation(err, bookingBriefUniqueIndex) {
		return nil, consultationsdomain.ErrBriefIsUsed
	}

	if err != nil {
		return nil, fmt.Errorf("repository.CreateBooking: %w", err)
	}

	return createdBooking, nil
}

// UpdateBookingSlot moves the booking to another slot and refreshes its consultation time.
func (rep *Repository) UpdateBookingSlot(ctx context.Context, id, slotID string, scheduledAt time.Time) error {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, updateBookingSlotSQL, id, slotID, scheduledAt)
	if db.IsUniqueViolation(err, bookingSlotUniqueIndex) {
		return consultationsdomain.ErrSlotNotAvailable
	}

	if err != nil {
		return fmt.Errorf("repository.UpdateBookingSlot: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return consultationsdomain.ErrBookingNotFound
	}

	return nil
}

// ConfirmBooking confirms a created booking and records the admin who did it.
func (rep *Repository) ConfirmBooking(ctx context.Context, id, adminID string) error {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, confirmBookingSQL, id, adminID)
	if err != nil {
		return fmt.Errorf("repository.ConfirmBooking: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return consultationsdomain.ErrBookingInvalidState
	}

	return nil
}

// CancelBookingByUser cancels the user's own booking that is not already cancelled or completed.
func (rep *Repository) CancelBookingByUser(ctx context.Context, id, userID string) error {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, cancelBookingByUserSQL, id, userID)
	if err != nil {
		return fmt.Errorf("repository.CancelBookingByUser: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return consultationsdomain.ErrBookingInvalidState
	}

	return nil
}

// CancelBookingByAdmin cancels a created booking, or a confirmed one only for the admin who confirmed it.
func (rep *Repository) CancelBookingByAdmin(ctx context.Context, id, adminID string) error {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, cancelBookingByAdminSQL, id, adminID)
	if err != nil {
		return fmt.Errorf("repository.CancelBookingByAdmin: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return consultationsdomain.ErrBookingInvalidState
	}

	return nil
}

// CompleteBooking completes a confirmed booking, only for the admin who confirmed it.
func (rep *Repository) CompleteBooking(ctx context.Context, id, adminID string) error {
	return rep.finishBooking(ctx, "CompleteBooking", consultationsdomain.CompletedBookingStatus, id, adminID)
}

// SetNoShowBooking marks a confirmed booking as a no-show, only for the admin who confirmed it.
func (rep *Repository) SetNoShowBooking(ctx context.Context, id, adminID string) error {
	return rep.finishBooking(ctx, "SetNoShowBooking", consultationsdomain.NoShowBookingStatus, id, adminID)
}

func (rep *Repository) finishBooking(ctx context.Context, method string, status consultationsdomain.BookingStatus, id, adminID string) error {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, finishBookingSQL, id, adminID, status)
	if err != nil {
		return fmt.Errorf("repository.%s: %w", method, err)
	}

	if tag.RowsAffected() == 0 {
		return consultationsdomain.ErrBookingInvalidState
	}

	return nil
}

// GetUserBookings lists all the user's bookings in any status, including past ones, with their brief, slot and consultant name, newest slot first.
func (rep *Repository) GetUserBookings(ctx context.Context, userID string, params pagination.Params) ([]*consultationsdomain.UserBooking, int, error) {
	return repository.GetCountAndParseListWithArgs(ctx, &rep.BaseRepository,
		getUserBookingsSQL, countUserBookingsSQL, "GetUserBookings", &params, scanUserBooking, []any{userID})
}

// GetAdminBookings lists bookings for admins, narrowed by the filters; the client's data comes from the booking's user.
func (rep *Repository) GetAdminBookings(ctx context.Context, filters consultationsdomain.GetAdminBookingFilters, params pagination.Params) ([]*consultationsdomain.AdminBooking, int, error) {
	return repository.GetCountAndParseListWithArgs(ctx, &rep.BaseRepository,
		getAdminBookingsSQL, countAdminBookingsSQL, "GetAdminBookings", &params, scanAdminBooking, []any{filters.ConsultantID, filters.IsConfirmedFilterAdded, filters.IsCanceledFilterAdded, filters.IsCompletedFilterAdded})
}

// AddNotesToBooking sets the admin's notes on a booking.
func (rep *Repository) AddNotesToBooking(ctx context.Context, notes, id string) error {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, addNotesToBookingSQL, id, notes)
	if err != nil {
		return fmt.Errorf("repository.AddNotesToBooking: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return consultationsdomain.ErrBookingNotFound
	}

	return nil
}

// GetBookingByIDByUser returns and locks the user's own booking.
func (rep *Repository) GetBookingByIDByUser(ctx context.Context, id, userID string) (*consultationsdomain.Booking, error) {
	booking, err := scanBooking(rep.QueryRunner(ctx).QueryRow(ctx, getBookingByIDByUserSQL, id, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, consultationsdomain.ErrBookingNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.GetBookingByIDByUser: %w", err)
	}

	return booking, nil
}

// GetBookingByIDByAdmin returns and locks a booking on the slot of the given consultant.
func (rep *Repository) GetBookingByIDByAdmin(ctx context.Context, id, adminID string) (*consultationsdomain.Booking, error) {
	booking, err := scanBooking(rep.QueryRunner(ctx).QueryRow(ctx, getBookingByIDByAdminSQL, id, adminID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, consultationsdomain.ErrBookingNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.GetBookingByIDByAdmin: %w", err)
	}

	return booking, nil
}

// GetBookingByBriefID returns the booking of the brief and locks its row; call it inside a transaction.
func (rep *Repository) GetBookingByBriefID(ctx context.Context, briefID string) (*consultationsdomain.Booking, error) {
	booking, err := scanBooking(rep.QueryRunner(ctx).QueryRow(ctx, getBookingByBriefIDSQL, briefID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, consultationsdomain.ErrBookingNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.GetBookingByBriefID: %w", err)
	}

	return booking, nil
}
