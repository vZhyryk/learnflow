package worker

import (
	"context"
	admindomain "learnflow_backend/internal/admin/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/shared/testutil"

	"github.com/redis/go-redis/v9"
)

// newTestAnnouncementFanOutWorker builds the worker directly so tests inject checkExists as a plain func
// instead of full content, course and article repository mocks.
func newTestAnnouncementFanOutWorker(runner db.QueryRunner, redisClient *redis.Client, announcementRepo admindomain.AnnouncementRepository, entityConfigs map[admindomain.EntityType]entityConfig) *AnnouncementFanOutWorker {
	testLogger := testutil.NewTestLogger()
	return &AnnouncementFanOutWorker{
		txRunner:         txRunner{db: runner},
		redisClient:      redisClient,
		logger:           testLogger,
		eventType:        string(events.EventAnnouncementApprove),
		aggregationType:  string(events.AggregationTypeAnnouncement),
		dlq:              NewDLQ(runner, testLogger),
		announcementRepo: announcementRepo,
		entityConfigs:    entityConfigs,
	}
}

func defaultTestEntityConfigs() map[admindomain.EntityType]entityConfig {
	return map[admindomain.EntityType]entityConfig{
		admindomain.ArticleEntityType: {
			checkExists:  func(_ context.Context, _ string) (bool, error) { return true, nil },
			recipientSQL: queryPlatformRecipients,
		},
		admindomain.ContentEntityType: {
			checkExists:      func(_ context.Context, _ string) (bool, error) { return true, nil },
			recipientSQL:     queryContentRecipients,
			takesEntityIDArg: true,
		},
		admindomain.CourseEntityType: {
			checkExists:      func(_ context.Context, _ string) (bool, error) { return true, nil },
			recipientSQL:     queryCourseRecipients,
			takesEntityIDArg: true,
		},
	}
}
