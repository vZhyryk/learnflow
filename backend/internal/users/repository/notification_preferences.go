package usersrepository

import (
	"context"
	"errors"
	"fmt"
	usersdomain "learnflow_backend/internal/users/domain"

	"github.com/jackc/pgx/v5"
)

var _ usersdomain.NotificationPreferencesRepository = (*Repository)(nil)

// GetNotificationPreferences returns the user's opt-out email flags; a user without a row gets the defaults.
func (rep *Repository) GetNotificationPreferences(ctx context.Context, userID string) (*usersdomain.NotificationPreferences, error) {
	prefs, err := scanNotificationPreferences(rep.QueryRunner(ctx).QueryRow(ctx, getNotificationPreferencesSQL, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return usersdomain.DefaultNotificationPreferences(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("repository.GetNotificationPreferences: %w", err)
	}

	return prefs, nil
}

// UpsertNotificationPreferences changes only the flags the request sets, creates the row if it is missing and returns the full result.
func (rep *Repository) UpsertNotificationPreferences(ctx context.Context, req usersdomain.ChangeNotificationPreferencesRequest) (*usersdomain.NotificationPreferences, error) {
	prefs, err := scanNotificationPreferences(rep.QueryRunner(ctx).QueryRow(ctx, upsertNotificationPreferencesSQL,
		req.UserID, req.EmailOnAnnouncement, req.EmailOnSupportReply, req.EmailOnSupportMessage))
	if err != nil {
		return nil, fmt.Errorf("repository.UpsertNotificationPreferences: %w", err)
	}

	return prefs, nil
}
