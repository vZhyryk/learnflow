package usersservice

import (
	"context"
	usersdomain "learnflow_backend/internal/users/domain"
)

// mockUserProfileRepo implements usersdomain.UserProfileRepository via function fields.
// Only set the fields needed for each test case — unset fields panic with a clear message.
type mockUserProfileRepo struct {
	getUserProfileByID func(ctx context.Context, userID string) (*usersdomain.UserProfile, error)
	updateUserProfile  func(ctx context.Context, userProfile *usersdomain.UserProfile) error
}

func (m *mockUserProfileRepo) GetUserProfileByID(ctx context.Context, userID string) (*usersdomain.UserProfile, error) {
	if m.getUserProfileByID == nil {
		panic("mockUserProfileRepo.getUserProfileByID not set")
	}
	return m.getUserProfileByID(ctx, userID)
}

func (m *mockUserProfileRepo) UpdateUserProfile(ctx context.Context, userProfile *usersdomain.UserProfile) error {
	if m.updateUserProfile == nil {
		panic("mockUserProfileRepo.updateUserProfile not set")
	}
	return m.updateUserProfile(ctx, userProfile)
}

// mockPrefsRepo implements usersdomain.NotificationPreferencesRepository via function fields.
type mockPrefsRepo struct {
	getNotificationPreferences    func(ctx context.Context, userID string) (*usersdomain.NotificationPreferences, error)
	upsertNotificationPreferences func(ctx context.Context, req usersdomain.ChangeNotificationPreferencesRequest) (*usersdomain.NotificationPreferences, error)
}

func (m *mockPrefsRepo) GetNotificationPreferences(ctx context.Context, userID string) (*usersdomain.NotificationPreferences, error) {
	if m.getNotificationPreferences == nil {
		panic("mockPrefsRepo.getNotificationPreferences not set")
	}
	return m.getNotificationPreferences(ctx, userID)
}

func (m *mockPrefsRepo) UpsertNotificationPreferences(ctx context.Context, req usersdomain.ChangeNotificationPreferencesRequest) (*usersdomain.NotificationPreferences, error) {
	if m.upsertNotificationPreferences == nil {
		panic("mockPrefsRepo.upsertNotificationPreferences not set")
	}
	return m.upsertNotificationPreferences(ctx, req)
}

func newTestService(repo *mockUserProfileRepo) *Service {
	return New(repo, &mockPrefsRepo{})
}

func newTestPrefsService(prefs *mockPrefsRepo) *Service {
	return New(&mockUserProfileRepo{}, prefs)
}
