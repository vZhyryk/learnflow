package worker

import (
	"context"
	"errors"
	"fmt"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/shared/repository"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	failedJobReasonPanic = "worker_panic"
	failedJobReasonBurst = "failure_burst"

	// A burst is failedJobBurstThreshold failed jobs within failedJobBurstWindow; critical alerts of one kind are
	// sent at most once per criticalAlertThrottle.
	failedJobBurstThreshold = 20
	failedJobBurstWindow    = "10 minutes"
	criticalAlertThrottle   = 15 * time.Minute
	failedJobBurstInterval  = time.Minute

	failedJobSummaryLines = 15

	redisKeyBurstAlert = "failed_jobs:burst_alert"
	redisKeyPanicAlert = "failed_jobs:panic_alert:"
)

var errNoAlertRecipients = errors.New("no active admin or subadmin to alert")

// failedJobAlertEvents are the alert emails themselves: their failures are never reported again, or one broken mailer
// would report its own failure forever.
var failedJobAlertEvents = []string{string(events.EventFailedJobDigest), string(events.EventFailedJobCritical)}

const (
	// queryClaimFailedJobs marks every not yet reported row and groups the reportable ones by event type.
	queryClaimFailedJobs = `
		WITH claimed AS (
			UPDATE failed_jobs
			SET alerted_at = now()
			WHERE alerted_at IS NULL
			RETURNING event_type, alerted_at
		)
		SELECT event_type, count(*), max(alerted_at)
		FROM claimed
		WHERE event_type <> ALL($1::text[])
		GROUP BY event_type
		ORDER BY count(*) DESC, event_type
	`

	queryCountRecentFailedJobs = `
		SELECT count(*)
		FROM failed_jobs
		WHERE failed_at > now() - interval '` + failedJobBurstWindow + `' AND event_type <> ALL($1::text[])
	`

	queryAlertRecipients = `
		SELECT u.id, u.email, COALESCE(NULLIF(up.first_name, ''), 'Admin')
		FROM users u
		LEFT JOIN user_profiles up ON up.user_id = u.id
		WHERE u.role IN ('admin', 'subadmin') AND u.status = 'active' AND u.deleted_at IS NULL
		ORDER BY u.created_at
	`
)

// FailedJobAlerter reports dead-letter queue failures to the admins: a digest of the new rows (NOTI-10) and, at once,
// a worker panic or a burst of failures. All alerts go through the outbox as per-admin email events.
type FailedJobAlerter struct {
	txRunner
	transactor Transactor
	outbox     *events.OutboxWriter
	redis      *redis.Client
	logger     *logger.Logger
}

// NewFailedJobAlerter returns a FailedJobAlerter; redis holds the throttle keys of the critical alerts.
func NewFailedJobAlerter(queryRunner db.QueryRunner, transactor Transactor, outbox *events.OutboxWriter, redisClient *redis.Client, jsonLogger *logger.Logger) *FailedJobAlerter {
	return &FailedJobAlerter{txRunner: txRunner{db: queryRunner}, transactor: transactor, outbox: outbox, redis: redisClient, logger: jsonLogger}
}

type alertRecipient struct {
	id, email, name string
}

type failedJobGroup struct {
	eventType string
	count     int
	batch     time.Time
}

// SendDigest reports the failed jobs that appeared since the previous digest: one email per admin with the totals per
// event type and the details attached as CSV. It sends nothing when there is nothing new.
func (a *FailedJobAlerter) SendDigest(ctx context.Context) error {
	return a.transactor.InTransaction(ctx, func(ctx context.Context) error {
		groups, err := a.claimFailedJobs(ctx)
		if err != nil {
			return err
		}
		if len(groups) == 0 {
			return nil
		}

		recipients, err := a.recipients(ctx)
		if err != nil {
			return err
		}

		total, summary := summarizeFailedJobs(groups)
		batchID := groups[0].batch.UTC().Format(time.RFC3339Nano)
		err = a.emitToRecipients(ctx, recipients, events.EventFailedJobDigest, func(r alertRecipient) any {
			return events.FailedJobDigestPayload{RecipientID: r.id, AdminName: r.name, Email: r.email, BatchID: batchID, Total: total, Summary: summary}
		})
		if err != nil {
			return fmt.Errorf("worker.SendDigest: %w", err)
		}

		return nil
	})
}

// CheckBurst sends a critical alert when failedJobBurstThreshold jobs failed within failedJobBurstWindow.
func (a *FailedJobAlerter) CheckBurst(ctx context.Context) error {
	var failed int
	if err := a.queryRunner(ctx).QueryRow(ctx, queryCountRecentFailedJobs, failedJobAlertEvents).Scan(&failed); err != nil {
		return fmt.Errorf("worker.CheckBurst: count: %w", err)
	}
	if failed < failedJobBurstThreshold {
		return nil
	}

	detail := fmt.Sprintf("%d failed jobs in the last %s", failed, failedJobBurstWindow)

	return a.alertCritical(ctx, redisKeyBurstAlert, failedJobReasonBurst, detail)
}

// WorkerPanicked sends a critical alert about a recovered worker panic; a failure to alert is only logged.
func (a *FailedJobAlerter) WorkerPanicked(ctx context.Context, workerName string) {
	detail := fmt.Sprintf("worker %s panicked and was restarted", workerName)
	if err := a.alertCritical(ctx, redisKeyPanicAlert+workerName, failedJobReasonPanic, detail); err != nil {
		a.logger.Error(fmt.Errorf("worker.WorkerPanicked: %w", err), map[string]any{"worker": workerName})
	}
}

// alertCritical emails every admin once per criticalAlertThrottle for the given throttle key.
func (a *FailedJobAlerter) alertCritical(ctx context.Context, throttleKey, reason, detail string) error {
	acquired, err := a.redis.SetNX(ctx, throttleKey, "1", criticalAlertThrottle).Result()
	if err != nil {
		return fmt.Errorf("worker.alertCritical: throttle: %w", err)
	}
	if !acquired {
		return nil
	}

	occurredAt := time.Now().UTC().Format(time.RFC3339)

	txErr := a.transactor.InTransaction(ctx, func(ctx context.Context) error {
		recipients, err := a.recipients(ctx)
		if err != nil {
			return err
		}

		err = a.emitToRecipients(ctx, recipients, events.EventFailedJobCritical, func(r alertRecipient) any {
			return events.FailedJobCriticalPayload{RecipientID: r.id, AdminName: r.name, Email: r.email, Reason: reason, Detail: detail, OccurredAt: occurredAt}
		})
		if err != nil {
			return fmt.Errorf("worker.alertCritical: %w", err)
		}

		return nil
	})
	if txErr != nil {
		a.releaseThrottle(ctx, throttleKey)
	}

	return txErr
}

// releaseThrottle frees the throttle key after a failed alert, so the next check can retry instead of staying silent.
func (a *FailedJobAlerter) releaseThrottle(ctx context.Context, throttleKey string) {
	if err := a.redis.Del(context.WithoutCancel(ctx), throttleKey).Err(); err != nil {
		a.logger.Error(fmt.Errorf("worker.releaseThrottle: %w", err), map[string]any{"key": throttleKey})
	}
}

// emitToRecipients puts one event per admin into the outbox; build makes the payload of one recipient.
func (a *FailedJobAlerter) emitToRecipients(ctx context.Context, recipients []alertRecipient, eventType events.EventType, build func(r alertRecipient) any) error {
	for _, r := range recipients {
		if err := a.outbox.Emit(ctx, events.AggregationTypeFailedJob, r.id, eventType, build(r)); err != nil {
			return err
		}
	}

	return nil
}

func (a *FailedJobAlerter) claimFailedJobs(ctx context.Context) ([]failedJobGroup, error) {
	rows, err := a.queryRunner(ctx).Query(ctx, queryClaimFailedJobs, failedJobAlertEvents)
	if err != nil {
		return nil, fmt.Errorf("worker.claimFailedJobs: %w", err)
	}
	defer rows.Close()

	return repository.CollectRows(rows, "worker.claimFailedJobs", func(row repository.RowScanner) (g failedJobGroup, err error) {
		err = row.Scan(&g.eventType, &g.count, &g.batch)
		return g, err
	})
}

// recipients returns the active admins and subadmins; none is an error, so the claimed rows stay unreported.
func (a *FailedJobAlerter) recipients(ctx context.Context) ([]alertRecipient, error) {
	rows, err := a.queryRunner(ctx).Query(ctx, queryAlertRecipients)
	if err != nil {
		return nil, fmt.Errorf("worker.recipients: %w", err)
	}
	defer rows.Close()

	recipients, err := repository.CollectRows(rows, "worker.recipients", func(row repository.RowScanner) (r alertRecipient, err error) {
		err = row.Scan(&r.id, &r.email, &r.name)
		return r, err
	})
	if err != nil {
		return nil, err
	}
	if len(recipients) == 0 {
		return nil, errNoAlertRecipients
	}

	return recipients, nil
}

// summarizeFailedJobs returns the total and one "event type: count" line per group, the most frequent first.
func summarizeFailedJobs(groups []failedJobGroup) (total int, summary string) {
	lines := make([]string, 0, len(groups))
	for i, g := range groups {
		total += g.count
		if i < failedJobSummaryLines {
			lines = append(lines, fmt.Sprintf("%s: %d", g.eventType, g.count))
		}
	}
	if len(groups) > failedJobSummaryLines {
		lines = append(lines, fmt.Sprintf("and %d more event types", len(groups)-failedJobSummaryLines))
	}

	return total, strings.Join(lines, "\n")
}

// FailedJobDigest tags the ScheduledWorker instantiation that sends the failed-job digest.
type FailedJobDigest string

// FailedJobBurst tags the ScheduledWorker instantiation that checks for a burst of failed jobs.
type FailedJobBurst string

const defaultFailedJobDigestInterval = 3 * time.Hour

// NewFailedJobDigestWorker returns a ScheduledWorker that sends the failed-job digest on every interval.
func NewFailedJobDigestWorker(jsonLogger *logger.Logger, interval time.Duration, alerter *FailedJobAlerter) *ScheduledWorker[FailedJobDigest] {
	// A ticker panics on a non-positive interval, which would restart the worker forever.
	if interval <= 0 {
		interval = defaultFailedJobDigestInterval
	}

	return NewScheduledWorker[FailedJobDigest](jsonLogger, interval, nameFailedJobDigest, alerter.SendDigest)
}

// NewFailedJobBurstWorker returns a ScheduledWorker that checks for a burst of failed jobs every minute.
func NewFailedJobBurstWorker(jsonLogger *logger.Logger, alerter *FailedJobAlerter) *ScheduledWorker[FailedJobBurst] {
	return NewScheduledWorker[FailedJobBurst](jsonLogger, failedJobBurstInterval, nameFailedJobBurst, alerter.CheckBurst)
}
