package usersservice

import (
	"context"
	"fmt"
	usersdomain "learnflow_backend/internal/users/domain"
)

// GetNotificationPreferences returns the user's opt-out email flags.
func (s *Service) GetNotificationPreferences(ctx context.Context, userID string) (*usersdomain.NotificationPreferences, error) {
	prefs, err := s.prefsRepo.GetNotificationPreferences(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("service.GetNotificationPreferences: %w", err)
	}
	return prefs, nil
}

// ChangeNotificationPreferences applies a partial update and returns the full flags.
func (s *Service) ChangeNotificationPreferences(ctx context.Context, req usersdomain.ChangeNotificationPreferencesRequest) (*usersdomain.NotificationPreferences, error) {
	prefs, err := s.prefsRepo.UpsertNotificationPreferences(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("service.ChangeNotificationPreferences: %w", err)
	}
	return prefs, nil
}
