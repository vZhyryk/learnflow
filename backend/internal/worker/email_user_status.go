package worker

import (
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"

	"github.com/redis/go-redis/v9"
)

// NewEmailUserBlockWorker returns an EmailWorker that notifies a user their account was blocked.
func NewEmailUserBlockWorker(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.UserNotificationPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.UserNotificationPayload]{
		EventType:       string(events.EventUserBlocked),
		AggregationType: string(events.AggregationTypeUser),
		Name:            "email_user_block",
		Schema:          "email_user_block.html",
		SchemaFields:    userNotificationFields(),
	})
}

// NewEmailUserUnBlockWorker returns an EmailWorker that notifies a user their account was unblocked.
func NewEmailUserUnBlockWorker(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.UserNotificationPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.UserNotificationPayload]{
		EventType:       string(events.EventUserUnBlocked),
		AggregationType: string(events.AggregationTypeUser),
		Name:            "email_user_unblock",
		Schema:          "email_user_unblock.html",
		SchemaFields:    userNotificationFields(),
	})
}

// NewEmailUserDeleteWorker returns an EmailWorker that notifies a user their account was deleted.
func NewEmailUserDeleteWorker(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.UserNotificationPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.UserNotificationPayload]{
		EventType:       string(events.EventUserDeleted),
		AggregationType: string(events.AggregationTypeUser),
		Name:            "email_user_delete",
		Schema:          "email_user_delete.html",
		SchemaFields:    userNotificationFields(),
	})
}

// NewEmailUserRestoreWorker returns an EmailWorker that notifies a user their account was restored.
func NewEmailUserRestoreWorker(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.UserNotificationPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.UserNotificationPayload]{
		EventType:       string(events.EventUserRestored),
		AggregationType: string(events.AggregationTypeUser),
		Name:            "email_user_restore",
		Schema:          "email_user_restore.html",
		SchemaFields:    userNotificationFields(),
	})
}

// NewEmailGrantAccessWorker returns an EmailWorker configured to handle access-granted events.
func NewEmailGrantAccessWorker(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.GrantAccessPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.GrantAccessPayload]{
		EventType:       string(events.EventGrantAccess),
		AggregationType: string(events.AggregationTypeUser),
		Name:            "email_grant_access",
		Schema:          "email_grant_access.html",
		SchemaFields: []SchemaField[events.GrantAccessPayload]{
			{Name: "name", Value: func(p events.GrantAccessPayload, _ string) string { return p.UserName }},
			{Name: "item_name", Value: func(p events.GrantAccessPayload, _ string) string { return p.ItemName }},
			{Name: "item_type", Value: func(p events.GrantAccessPayload, _ string) string { return p.ItemType }},
		},
	})
}
