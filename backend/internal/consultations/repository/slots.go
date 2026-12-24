package consultationsrepository

import (
	"context"
	"errors"
	"fmt"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/repository"
	"time"

	"github.com/jackc/pgx/v5"
)

// GetAvailableSlots returns the free slots with from <= date <= to, ordered by date and start time, with their count.
// A non-nil consultantID narrows the list to that consultant.
func (rep *Repository) GetAvailableSlots(ctx context.Context, from, to, notBefore time.Time, consultantID *string) ([]*consultationsdomain.PublicSlot, int, error) {
	return repository.GetCountAndParseListWithArgs(ctx, &rep.BaseRepository,
		getAvailableSlotsSQL, countAvailableSlotsSQL, "GetAvailableSlots", nil, scanPublicSlot, []any{from, to, consultantID, notBefore})
}

// GetAllSlots returns every slot with from <= date <= to for the admin calendar, with the holder of booked slots.
// A non-nil consultantID narrows the list to that consultant.
func (rep *Repository) GetAllSlots(ctx context.Context, from, to time.Time, consultantID *string) ([]*consultationsdomain.Slot, int, error) {
	return repository.GetCountAndParseListWithArgs(ctx, &rep.BaseRepository,
		getAllSlotsSQL, countAllSlotsSQL, "GetAllSlots", nil, scanAdminSlot, []any{from, to, consultantID})
}

// GetSlotsByIDsForUpdate locks and returns the existing slots among ids; call it inside a transaction.
func (rep *Repository) GetSlotsByIDsForUpdate(ctx context.Context, ids []string) ([]*consultationsdomain.Slot, error) {
	return repository.GetAndParseListWithArgs(ctx, &rep.BaseRepository,
		getSlotsByIDsForUpdateSQL, "GetSlotsByIDsForUpdate", nil, scanSlot, []any{ids})
}

// UpdateSlotsStatus sets status on every given slot that is not booked and records updatedBy.
// It fails when fewer rows changed than ids given, i.e. a slot was booked or removed after it was locked.
func (rep *Repository) UpdateSlotsStatus(ctx context.Context, ids []string, status consultationsdomain.SlotStatus, updatedBy string) error {
	if len(ids) == 0 {
		return nil
	}

	tag, err := rep.QueryRunner(ctx).Exec(ctx, updateSlotsStatusSQL, status, updatedBy, ids)
	if err != nil {
		return fmt.Errorf("repository.UpdateSlotsStatus: %w", err)
	}

	if int(tag.RowsAffected()) != len(ids) {
		return fmt.Errorf("repository.UpdateSlotsStatus: updated %d of %d slots", tag.RowsAffected(), len(ids))
	}

	return nil
}

// CreateSlotsIfMissing inserts a slot of durationMinutes for every (dates[i], starts[i]) pair of the consultant,
// skipping pairs that already exist. dates and starts must have equal length.
func (rep *Repository) CreateSlotsIfMissing(ctx context.Context, consultantID string, dates []time.Time, starts []string, durationMinutes int) error {
	if len(dates) != len(starts) {
		return fmt.Errorf("repository.CreateSlotsIfMissing: %d dates and %d start times", len(dates), len(starts))
	}

	if len(dates) == 0 {
		return nil
	}

	_, err := rep.QueryRunner(ctx).Exec(ctx, createSlotsIfMissingSQL, consultantID, dates, starts, durationMinutes)
	if err != nil {
		return fmt.Errorf("repository.CreateSlotsIfMissing: %w", err)
	}

	return nil
}

// GetConsultants returns the active admin accounts, who conduct consultations, with their optional profile data.
func (rep *Repository) GetConsultants(ctx context.Context) ([]*consultationsdomain.User, error) {
	return repository.GetAndParseListWithArgs(ctx, &rep.BaseRepository,
		getConsultantsSQL, "GetConsultants", nil, scanConsultant, nil)
}

// GetUserByID returns a user with their profile names, email and whether the account is active; ErrUserNotFound when no such row exists.
func (rep *Repository) GetUserByID(ctx context.Context, id string) (*consultationsdomain.User, error) {
	user, err := scanUser(rep.QueryRunner(ctx).QueryRow(ctx, getUserByIDSQL, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, consultationsdomain.ErrUserNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("repository.GetUserByID: %w", err)
	}

	return user, nil
}

// GetSlotByID returns the slot or ErrSlotNotFound.
func (rep *Repository) GetSlotByID(ctx context.Context, id string) (*consultationsdomain.Slot, error) {
	slot, err := scanSlot(rep.QueryRunner(ctx).QueryRow(ctx, getSlotByIDSQL, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, consultationsdomain.ErrSlotNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("repository.GetSlotByID: %w", err)
	}

	return slot, nil
}

// ScheduleBookSlot books an available slot; it returns ErrSlotNotAvailable when the slot is not available any more.
func (rep *Repository) ScheduleBookSlot(ctx context.Context, id, updatedBy string) error {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, scheduleBookSlotSQL, id, updatedBy)
	if err != nil {
		return fmt.Errorf("repository.ScheduleBookSlot: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return consultationsdomain.ErrSlotNotAvailable
	}

	return nil
}

// FreeSlot makes a booked slot available again; it returns ErrSlotNotAvailable when the slot is not booked.
func (rep *Repository) FreeSlot(ctx context.Context, id, updatedBy string) (*consultationsdomain.Slot, error) {
	slot, err := scanSlot(rep.QueryRunner(ctx).QueryRow(ctx, freeSlotSQL, id, updatedBy))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, consultationsdomain.ErrSlotNotAvailable
	}
	if err != nil {
		return nil, fmt.Errorf("repository.FreeSlot: %w", err)
	}

	return slot, nil
}
