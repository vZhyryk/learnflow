package consultationsrepository

import (
	"context"
	"errors"
	"fmt"
	consultationsdomain "learnflow_backend/internal/consultations/domain"

	"github.com/jackc/pgx/v5"
)

// CreateBrief inserts a brief and returns the stored row.
func (rep *Repository) CreateBrief(ctx context.Context, brief *consultationsdomain.Brief) (*consultationsdomain.Brief, error) {
	createdBrief, err := scanBrief(rep.QueryRunner(ctx).QueryRow(ctx, insertBriefSQL, brief.UserID, brief.SlotID, brief.GoalType, brief.Goal, brief.Context))
	if err != nil {
		return nil, fmt.Errorf("repository.CreateBrief: %w", err)
	}

	return createdBrief, nil
}

// UpdateContextBrief changes the goal type, goal and context of the owner's brief.
func (rep *Repository) UpdateContextBrief(ctx context.Context, brief consultationsdomain.Brief) error {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, updateContextBriefSQL, brief.ID, brief.UserID, brief.GoalType, brief.Goal, brief.Context)
	if err != nil {
		return fmt.Errorf("repository.UpdateContextBrief: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return consultationsdomain.ErrBriefNotFound
	}

	return nil
}

// AddNotesToBrief sets the review notes of a brief on the slot of the given consultant.
func (rep *Repository) AddNotesToBrief(ctx context.Context, notes, id, adminID string) error {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, addNotesToBriefSQL, id, notes, adminID)
	if err != nil {
		return fmt.Errorf("repository.AddNotesToBrief: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return consultationsdomain.ErrBriefNotFound
	}

	return nil
}

// UpdateSlotBrief moves the user's brief to another slot.
func (rep *Repository) UpdateSlotBrief(ctx context.Context, briefID, userID, slotID string) error {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, updateSlotBriefSQL, briefID, userID, slotID)
	if err != nil {
		return fmt.Errorf("repository.UpdateSlotBrief: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return consultationsdomain.ErrBriefNotFound
	}

	return nil
}

// GetBriefByID returns the brief and locks its row; call it inside a transaction.
func (rep *Repository) GetBriefByID(ctx context.Context, briefID string) (*consultationsdomain.Brief, error) {
	createdBrief, err := scanBrief(rep.QueryRunner(ctx).QueryRow(ctx, getBriefByIDSQL, briefID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, consultationsdomain.ErrBriefNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.GetBriefByID: %w", err)
	}

	return createdBrief, nil
}
