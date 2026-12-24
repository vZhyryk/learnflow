package activitydomain

import (
	"context"
	"encoding/json"

	"learnflow_backend/internal/shared/pagination"
)

// ActivityRepository persists and reads the user activity log.
type ActivityRepository interface {
	InsertLog(ctx context.Context, userID *string, eventType, resourceType, resourceID string, metadata json.RawMessage) error
	GetUserActivity(ctx context.Context, userID string, params pagination.Params) ([]*ActivityLog, int, error)
}

// Service is the activity use-case layer: it exposes the user's own history.
type Service interface {
	GetUserHistory(ctx context.Context, userID string, params pagination.Params) ([]*ActivityLog, int, error)
}
