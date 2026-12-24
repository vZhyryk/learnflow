package usersdomain

import (
	"context"
)

// Service defines the business operations for the users module.
type Service interface {
	ChangeUserProfile(ctx context.Context, req ChangeUserProfileRequest) error
	GetUserProfile(ctx context.Context, userID string) (*UserProfile, error)
	GetNotificationPreferences(ctx context.Context, userID string) (*NotificationPreferences, error)
	ChangeNotificationPreferences(ctx context.Context, req ChangeNotificationPreferencesRequest) (*NotificationPreferences, error)
}

// UserProfileRepository defines persistence operations for UserProfile.
type UserProfileRepository interface {
	GetUserProfileByID(ctx context.Context, userID string) (*UserProfile, error)
	UpdateUserProfile(ctx context.Context, userProfile *UserProfile) error
}

// NotificationPreferencesRepository persists the opt-out email flags of a user.
type NotificationPreferencesRepository interface {
	// GetNotificationPreferences returns the stored flags; a user without a row gets the defaults.
	GetNotificationPreferences(ctx context.Context, userID string) (*NotificationPreferences, error)
	// UpsertNotificationPreferences changes only the flags the request sets, creates the row if it is missing and returns the full result.
	UpsertNotificationPreferences(ctx context.Context, req ChangeNotificationPreferencesRequest) (*NotificationPreferences, error)
}
