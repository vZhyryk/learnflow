package worker

import (
	"context"
	"errors"
	"fmt"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/infrastructure/metrics"
	"time"
)

const cleanupBatchSize = 1000

// CleanupWorker is a ticker-based retention worker: each tick deletes rows matching cleanUpQuery in batches of
// cleanupBatchSize; every constructor supplies its own query.
type CleanupWorker[T any] struct {
	txRunner
	pollInterval time.Duration
	cleanUpQuery string
	workerName   string
	logger       *logger.Logger
	metrics      *metrics.WorkerMetrics
}

// NewCleanupWorker returns a CleanupWorker wired with the given query and poll interval.
func NewCleanupWorker[T any](queryRunner db.QueryRunner, jsonLogger *logger.Logger, pollInterval time.Duration, cleanUpQuery, workerName string) *CleanupWorker[T] {
	return &CleanupWorker[T]{txRunner: txRunner{db: queryRunner}, logger: jsonLogger, pollInterval: pollInterval, cleanUpQuery: cleanUpQuery, workerName: workerName}
}

// Run polls once at start, so frequent restarts cannot postpone the cleanup, then on pollInterval until ctx is cancelled.
func (w *CleanupWorker[T]) Run(ctx context.Context) {
	w.poll(ctx)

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

func (w *CleanupWorker[T]) attachMetrics(m *metrics.WorkerMetrics) { w.metrics = m }

func (w *CleanupWorker[T]) metricName() string { return w.workerName }

func (w *CleanupWorker[T]) poll(ctx context.Context) {
	start := time.Now()
	deleted, err := w.deleteBatches(ctx)
	if errors.Is(err, context.Canceled) {
		return
	}

	w.metrics.AddCleaned(w.workerName, deleted)
	w.metrics.ObserveJob(w.workerName, time.Since(start), err)
	if err != nil {
		w.logger.Error(fmt.Errorf("%s.poll: %w", w.workerName, err), map[string]any{"worker": w.workerName})
	}
}

// deleteBatches runs the cleanup query until a batch comes back partial and returns how many rows it deleted.
func (w *CleanupWorker[T]) deleteBatches(ctx context.Context) (int64, error) {
	var deleted int64
	for {
		select {
		case <-ctx.Done():
			return deleted, fmt.Errorf("worker.deleteBatches: %w", ctx.Err())
		default:
		}

		tag, err := w.queryRunner(ctx).Exec(ctx, w.cleanUpQuery)
		if err != nil {
			return deleted, fmt.Errorf("worker.deleteBatches: exec: %w", err)
		}

		deleted += tag.RowsAffected()
		if tag.RowsAffected() < cleanupBatchSize {
			return deleted, nil
		}
	}
}

// batchDeleteSQL deletes at most cleanupBatchSize rows of table that match where; both are constants of this package.
func batchDeleteSQL(table, where string) string {
	return fmt.Sprintf(`
	DELETE FROM %[1]s
	WHERE id IN (
		SELECT id FROM %[1]s
		WHERE %[2]s
		LIMIT %[3]d
	)
`, table, where, cleanupBatchSize)
}

var queryDeletePublishedOutbox = batchDeleteSQL("event_outbox", "status = 'published' AND published_at < now() - interval '7 days'")

// OutboxCleanupWorker periodically deletes old published event_outbox rows so the table
// doesn't grow unbounded.
type OutboxCleanupWorker string

// NewOutboxCleanupWorker returns an OutboxCleanupWorker that runs on pollInterval.
func NewOutboxCleanupWorker(queryRunner db.QueryRunner, jsonLogger *logger.Logger, pollInterval time.Duration) *CleanupWorker[OutboxCleanupWorker] {
	return NewCleanupWorker[OutboxCleanupWorker](queryRunner, jsonLogger, pollInterval, queryDeletePublishedOutbox, nameOutboxCleanup)
}

// queryDeleteAnnouncementDeliveries also drops pending rows the delivery poller can no longer pick up (announcement
// expired, or recipient deleted, blocked or opted out since the fan-out), so they do not stay pending forever.
var queryDeleteAnnouncementDeliveries = fmt.Sprintf(`
	DELETE FROM announcement_email_deliveries
	WHERE id IN (
        SELECT aed.id FROM announcement_email_deliveries aed
        WHERE aed.updated_at < now() - interval '7 days'
        AND (
            aed.status IN ('sent', 'failed')
            OR NOT EXISTS (
                SELECT 1 FROM users u
                JOIN announcements an ON an.id = aed.announcement_id
                LEFT JOIN notification_preferences np ON np.user_id = u.id
                WHERE u.id = aed.user_id AND u.deleted_at IS NULL AND u.status = 'active'
                AND (an.expires_at IS NULL OR an.expires_at > now())
                AND (an.entity_type IN ('course', 'content_item') OR COALESCE(np.email_on_announcement, true))
            )
        )
        LIMIT %d
	)
`, cleanupBatchSize)

// AnnouncementCleanUpWorker is a phantom type parameterizing CleanupWorker[T] for
// announcement_email_deliveries, mirroring OutboxCleanupWorker for event_outbox.
type AnnouncementCleanUpWorker string

// NewAnnouncementCleanUpWorker returns a CleanupWorker that deletes old
// sent/failed announcement_email_deliveries rows on pollInterval.
func NewAnnouncementCleanUpWorker(queryRunner db.QueryRunner, jsonLogger *logger.Logger, pollInterval time.Duration) *CleanupWorker[AnnouncementCleanUpWorker] {
	return NewCleanupWorker[AnnouncementCleanUpWorker](queryRunner, jsonLogger, pollInterval, queryDeleteAnnouncementDeliveries, nameAnnouncementCleanup)
}

// queryDeleteBookingReminders drops reminders a week after their send_until: sent ones are history, pending ones belong
// to a booking that was never confirmed in time.
var queryDeleteBookingReminders = batchDeleteSQL("booking_reminders", "send_until < now() - interval '7 days'")

// BookingReminderCleanupWorker is a phantom type parameterizing CleanupWorker[T] for booking_reminders.
type BookingReminderCleanupWorker string

// NewBookingReminderCleanupWorker returns a CleanupWorker that deletes booking_reminders a week past their send_until.
func NewBookingReminderCleanupWorker(queryRunner db.QueryRunner, jsonLogger *logger.Logger, pollInterval time.Duration) *CleanupWorker[BookingReminderCleanupWorker] {
	return NewCleanupWorker[BookingReminderCleanupWorker](queryRunner, jsonLogger, pollInterval, queryDeleteBookingReminders, nameBookingReminderCleanup)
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
	return batchDeleteSQL(table, "expires_at < now()")
}

var queryDeleteExpiredSessions = batchDeleteSQL("user_sessions",
	fmt.Sprintf("expires_at < now() - interval '%[1]s' OR revoked_at < now() - interval '%[1]s'", sessionRetention))

// TokenCleanupWorker is a phantom type parameterizing CleanupWorker[T] for the one-time token tables.
type TokenCleanupWorker string

// NewTokenCleanupWorkers returns one CleanupWorker per token table, deleting expired rows on pollInterval.
func NewTokenCleanupWorkers(queryRunner db.QueryRunner, jsonLogger *logger.Logger, pollInterval time.Duration) []Worker {
	workers := make([]Worker, 0, len(tokenTables))
	for _, table := range tokenTables {
		workers = append(workers, NewCleanupWorker[TokenCleanupWorker](
			queryRunner, jsonLogger, pollInterval, deleteExpiredTokensQuery(table), nameTokenCleanupPrefix+table))
	}

	return workers
}

// SessionCleanupWorker is a phantom type parameterizing CleanupWorker[T] for user_sessions.
type SessionCleanupWorker string

// NewSessionCleanupWorker returns a CleanupWorker that deletes sessions expired or revoked longer than
// sessionRetention ago.
func NewSessionCleanupWorker(queryRunner db.QueryRunner, jsonLogger *logger.Logger, pollInterval time.Duration) *CleanupWorker[SessionCleanupWorker] {
	return NewCleanupWorker[SessionCleanupWorker](queryRunner, jsonLogger, pollInterval, queryDeleteExpiredSessions, nameSessionCleanup)
}

// failedJobRetention bounds how long a resolved failed job, whose payload holds personal data, is kept.
const failedJobRetention = "30 days"

var queryDeleteResolvedFailedJobs = batchDeleteSQL("failed_jobs",
	fmt.Sprintf("resolved_at < now() - interval '%s'", failedJobRetention))

// FailedJobCleanupWorker is a phantom type parameterizing CleanupWorker[T] for failed_jobs.
type FailedJobCleanupWorker string

// NewFailedJobCleanupWorker returns a CleanupWorker that deletes failed jobs resolved longer than failedJobRetention ago.
func NewFailedJobCleanupWorker(queryRunner db.QueryRunner, jsonLogger *logger.Logger, pollInterval time.Duration) *CleanupWorker[FailedJobCleanupWorker] {
	return NewCleanupWorker[FailedJobCleanupWorker](queryRunner, jsonLogger, pollInterval, queryDeleteResolvedFailedJobs, nameFailedJobCleanup)
}

// emailNotificationRetention keeps the email delivery records of notifications long enough for support questions;
// in-app notifications (the bell) are never removed here.
const emailNotificationRetention = "90 days"

var queryDeleteEmailNotifications = batchDeleteSQL("notifications",
	fmt.Sprintf("channel = 'email' AND created_at < now() - interval '%s'", emailNotificationRetention))

// NotificationCleanupWorker is a phantom type parameterizing CleanupWorker[T] for the email rows of notifications.
type NotificationCleanupWorker string

// NewNotificationCleanupWorker returns a CleanupWorker that deletes email notification records older than
// emailNotificationRetention.
func NewNotificationCleanupWorker(queryRunner db.QueryRunner, jsonLogger *logger.Logger, pollInterval time.Duration) *CleanupWorker[NotificationCleanupWorker] {
	return NewCleanupWorker[NotificationCleanupWorker](queryRunner, jsonLogger, pollInterval, queryDeleteEmailNotifications, nameNotificationCleanup)
}
