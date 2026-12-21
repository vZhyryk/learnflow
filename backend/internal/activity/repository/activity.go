package activityrepository

import (
	"context"
	"encoding/json"
	"fmt"

	activitydomain "learnflow_backend/internal/activity/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/repository"
)

var _ activitydomain.ActivityRepository = (*Repository)(nil)

// InsertLog validates and persists one activity entry; a nil userID records an anonymous event.
func (rep *Repository) InsertLog(ctx context.Context, userID *string, eventType, resourceType, resourceID string, metadata json.RawMessage) error {
	entry := &activitydomain.ActivityLog{
		UserID:       userID,
		EventType:    activitydomain.EventType(eventType),
		ResourceType: activitydomain.ResourceType(resourceType),
		ResourceID:   resourceID,
		MetadataJSON: metadata,
	}
	if err := entry.Validate(); err != nil {
		return fmt.Errorf("repository.InsertLog: %w", err)
	}

	var metadataArg any
	if len(metadata) > 0 {
		metadataArg = []byte(metadata)
	}

	if _, err := rep.QueryRunner(ctx).Exec(ctx, insertActivitySQL, userID, eventType, resourceType, resourceID, metadataArg); err != nil {
		return fmt.Errorf("repository.InsertLog: %w", err)
	}
	return nil
}

// GetUserActivity returns the user's activity, newest first, and the total row count.
func (rep *Repository) GetUserActivity(ctx context.Context, userID string, params pagination.Params) ([]*activitydomain.ActivityLog, int, error) {
	return repository.GetCountAndParseListWithArgs(ctx, &rep.BaseRepository, getUserActivitySQL, countUserActivitySQL,
		"GetUserActivity", &params, scanActivityLog, []any{userID})
}
