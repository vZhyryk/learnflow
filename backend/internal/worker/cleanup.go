package worker

import (
	"context"
	"fmt"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"
	"time"
)

const cleanupBatchSize = 1000

// CleanupWorker is a generic ticker-based retention worker: on each tick it deletes rows
// matching cleanUpQuery in batches until a batch affects fewer than cleanupBatchSize rows.
// One generic engine, different table/query per instantiation — see
// NewOutboxCleanupWorker (event_outbox) and NewAnnouncementCleanUpWorker
// (announcement_email_deliveries).
type CleanupWorker[T any] struct {
	pollInterval time.Duration
	cleanUpQuery string
	workerName   string
	db           db.QueryRunner
	logger       *logger.Logger
}

// NewCleanupWorker returns a CleanupWorker wired with the given query and poll interval.
func NewCleanupWorker[T any](queryRunner db.QueryRunner, jsonLogger *logger.Logger, pollInterval time.Duration, cleanUpQuery, workerName string) *CleanupWorker[T] {
	return &CleanupWorker[T]{db: queryRunner, logger: jsonLogger, pollInterval: pollInterval, cleanUpQuery: cleanUpQuery, workerName: workerName}
}

func (w *CleanupWorker[T]) queryRunner(ctx context.Context) db.QueryRunner {
	return db.FallbackQueryRunner(ctx, w.db)
}

// Run polls on pollInterval until ctx is cancelled.
func (w *CleanupWorker[T]) Run(ctx context.Context) {
	ticker := time.NewTicker(w.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.poll(ctx)
		}
	}
}

func (w *CleanupWorker[T]) poll(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		tag, err := w.queryRunner(ctx).Exec(ctx, w.cleanUpQuery)
		if err != nil {
			w.logger.Error(fmt.Errorf("%s.poll: %w", w.workerName, err), map[string]any{"worker": w.workerName})
			return
		}

		if tag.RowsAffected() < cleanupBatchSize {
			return
		}
	}
}

const deleteOutboxPublishedBatchSQL = `
	DELETE FROM event_outbox
	WHERE id IN (
		SELECT id FROM event_outbox
		WHERE status = 'published' AND published_at < now() - interval '7 days'
		LIMIT 1000
	)
`

// OutboxCleanupWorker periodically deletes old published event_outbox rows so the table
// doesn't grow unbounded.
type OutboxCleanupWorker string

// NewOutboxCleanupWorker returns an OutboxCleanupWorker that runs on pollInterval.
func NewOutboxCleanupWorker(queryRunner db.QueryRunner, jsonLogger *logger.Logger, pollInterval time.Duration) *CleanupWorker[OutboxCleanupWorker] {
	return NewCleanupWorker[OutboxCleanupWorker](queryRunner, jsonLogger, pollInterval, deleteOutboxPublishedBatchSQL, "OutboxCleanupWorker")
}

const announcementCleanUpQuery = `
	DELETE FROM announcement_email_deliveries
	WHERE id IN (
        SELECT id FROM announcement_email_deliveries
        WHERE status IN ('sent', 'failed') AND updated_at < now() - interval '7 days'
        LIMIT 1000
	)
`

// AnnouncementCleanUpWorker is a phantom type parameterizing CleanupWorker[T] for
// announcement_email_deliveries, mirroring OutboxCleanupWorker for event_outbox.
type AnnouncementCleanUpWorker string

// NewAnnouncementCleanUpWorker returns a CleanupWorker that deletes old
// sent/failed announcement_email_deliveries rows on pollInterval.
func NewAnnouncementCleanUpWorker(queryRunner db.QueryRunner, jsonLogger *logger.Logger, pollInterval time.Duration) *CleanupWorker[AnnouncementCleanUpWorker] {
	return NewCleanupWorker[AnnouncementCleanUpWorker](queryRunner, jsonLogger, pollInterval, announcementCleanUpQuery, "AnnouncementCleanupWorker")
}

// sessionRetention keeps expired/revoked sessions long enough for refresh-token reuse detection
// (previous_refresh_hash lookups) and support questions before they are deleted.
const sessionRetention = "30 days"

// tokenTables are the single-use token tables whose expired rows are removed.
var tokenTables = []string{
	"email_verification_tokens",
	"password_reset_tokens",
	"email_change_tokens",
	"account_recovery_tokens",
}

func deleteExpiredTokensQuery(table string) string {
	return fmt.Sprintf(`
	DELETE FROM %[1]s
	WHERE id IN (
		SELECT id FROM %[1]s
		WHERE expires_at < now()
		LIMIT %[2]d
	)
`, table, cleanupBatchSize)
}

var deleteExpiredSessionsQuery = fmt.Sprintf(`
	DELETE FROM user_sessions
	WHERE id IN (
		SELECT id FROM user_sessions
		WHERE expires_at < now() - interval '%[1]s'
			OR revoked_at < now() - interval '%[1]s'
		LIMIT %[2]d
	)
`, sessionRetention, cleanupBatchSize)

// TokenCleanupWorker is a phantom type parameterizing CleanupWorker[T] for the one-time token tables.
type TokenCleanupWorker string

// NewTokenCleanupWorkers returns one CleanupWorker per token table, deleting expired rows on pollInterval.
func NewTokenCleanupWorkers(queryRunner db.QueryRunner, jsonLogger *logger.Logger, pollInterval time.Duration) []Worker {
	workers := make([]Worker, 0, len(tokenTables))
	for _, table := range tokenTables {
		workers = append(workers, NewCleanupWorker[TokenCleanupWorker](
			queryRunner, jsonLogger, pollInterval, deleteExpiredTokensQuery(table), "TokenCleanupWorker:"+table))
	}

	return workers
}

// SessionCleanupWorker is a phantom type parameterizing CleanupWorker[T] for user_sessions.
type SessionCleanupWorker string

// NewSessionCleanupWorker returns a CleanupWorker that deletes sessions expired or revoked longer than
// sessionRetention ago.
func NewSessionCleanupWorker(queryRunner db.QueryRunner, jsonLogger *logger.Logger, pollInterval time.Duration) *CleanupWorker[SessionCleanupWorker] {
	return NewCleanupWorker[SessionCleanupWorker](queryRunner, jsonLogger, pollInterval, deleteExpiredSessionsQuery, "SessionCleanupWorker")
}
