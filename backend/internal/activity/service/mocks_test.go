package activityservice

import (
	"context"
	"encoding/json"

	activitydomain "learnflow_backend/internal/activity/domain"
	"learnflow_backend/internal/shared/pagination"
)

type mockActivityRepo struct {
	insertLog       func(ctx context.Context, userID *string, eventType, resourceType, resourceID string, metadata json.RawMessage) error
	getUserActivity func(ctx context.Context, userID string, params pagination.Params) ([]*activitydomain.ActivityLog, int, error)
}

func (m *mockActivityRepo) InsertLog(ctx context.Context, userID *string, eventType, resourceType, resourceID string, metadata json.RawMessage) error {
	if m.insertLog == nil {
		panic("mockActivityRepo.InsertLog not set")
	}

	return m.insertLog(ctx, userID, eventType, resourceType, resourceID, metadata)
}

func (m *mockActivityRepo) GetUserActivity(ctx context.Context, userID string, params pagination.Params) ([]*activitydomain.ActivityLog, int, error) {
	if m.getUserActivity == nil {
		panic("mockActivityRepo.GetUserActivity not set")
	}

	return m.getUserActivity(ctx, userID, params)
}

func newTestService(repo *mockActivityRepo) *Service {
	return New(repo)
}
