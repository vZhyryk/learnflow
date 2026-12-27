package worker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/infrastructure/metrics"
	"learnflow_backend/internal/infrastructure/retry"
	"learnflow_backend/internal/shared/repository"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
)

const (
	attemptsCount = 3

	// idempotencyProcessingTTL holds a message as "being processed" (a crash frees it after this time);
	// idempotencyDoneTTL remembers a finished message against duplicates.
	idempotencyProcessingTTL = 10 * time.Minute
	idempotencyDoneTTL       = 24 * time.Hour
	settleTimeout            = 5 * time.Second

	querySelectNotificationPreferences = `
		SELECT email_on_support_reply, email_on_support_message, email_on_announcement
		FROM notification_preferences
		WHERE user_id = $1
	`

	queryInsertEmailNotification = `
		INSERT INTO notifications (user_id, kind, channel, delivery_status, payload_json, sent_at)
		VALUES ($1, $2, 'email', $3, $4, $5)
	`

	deliverySent    = "sent"
	deliverySkipped = "skipped"
	deliveryFailed  = "failed"
)

// notificationPreferences mirrors the opt-out email flags of a notification_preferences row; every other
// email is mandatory and has no flag.
type notificationPreferences struct {
	EmailOnSupportReply   bool
	EmailOnSupportMessage bool
	EmailOnAnnouncement   bool
}

// defaultNotificationPreferences matches the column defaults: every email is on.
func defaultNotificationPreferences() *notificationPreferences {
	return &notificationPreferences{
		EmailOnSupportReply:   true,
		EmailOnSupportMessage: true,
		EmailOnAnnouncement:   true,
	}
}

func scanPreferences(row repository.RowScanner) (*notificationPreferences, error) {
	preferences := &notificationPreferences{}
	err := row.Scan(
		&preferences.EmailOnSupportReply,
		&preferences.EmailOnSupportMessage,
		&preferences.EmailOnAnnouncement,
	)
	if err != nil {
		return nil, err
	}

	return preferences, nil
}

// Config holds the event-type metadata, the email template and the template variables of an EmailWorker.
type Config[T requiredFielder] struct {
	EventType       string
	AggregationType string
	Name            string
	Schema          string
	SchemaFields    []SchemaField[T]

	// NotificationKind turns on the notification flow (every outcome is recorded in notifications); empty for account emails.
	NotificationKind string
	RecipientID      func(p T) string
	// PrefField is set only for opt-out emails: the flag is checked first and a refusal is recorded as skipped.
	PrefField func(*notificationPreferences) bool
	// Attachments builds the files sent with one email; cleanup removes them after the attempt.
	Attachments func(ctx context.Context, q db.QueryRunner, p T) (paths []string, cleanup func(), err error)
}

// EmailWorker is a generic Redis BRPop consumer that validates, deduplicates and processes email events;
// each email worker is this type with its own payload T and Config[T].
type EmailWorker[T requiredFielder] struct {
	redisClient *redis.Client
	logger      *logger.Logger
	mailer      Mailer
	dlq         *DLQWriter
	baseURL     string
	cfg         Config[T]
	queryRunner db.QueryRunner
	metrics     *metrics.WorkerMetrics
}

// getPreferences reads the user's email opt-ins; a user without a preferences row gets the column defaults (all on).
func (w *EmailWorker[T]) getPreferences(ctx context.Context, userID string) (*notificationPreferences, error) {
	preferences, err := scanPreferences(w.queryRunner.QueryRow(ctx, querySelectNotificationPreferences, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultNotificationPreferences(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: get notification preferences: %w", w.cfg.EventType, err)
	}

	return preferences, nil
}

// EmailDeps are the dependencies every email worker is wired with.
type EmailDeps struct {
	QueryRunner db.QueryRunner
	Redis       *redis.Client
	Logger      *logger.Logger
	Mailer      Mailer
	BaseURL     string
}

// NewEmailWorker returns an EmailWorker wired with the provided dependencies and config.
func NewEmailWorker[T requiredFielder](deps EmailDeps, cfg Config[T]) *EmailWorker[T] {
	if cfg.PrefField != nil && (cfg.NotificationKind == "" || cfg.RecipientID == nil) {
		panic("worker: " + cfg.Name + ": PrefField needs NotificationKind and RecipientID, otherwise the opt-out is never checked")
	}

	return &EmailWorker[T]{
		redisClient: deps.Redis,
		logger:      deps.Logger,
		mailer:      deps.Mailer,
		dlq:         NewDLQ(deps.QueryRunner, deps.Logger),
		baseURL:     deps.BaseURL,
		cfg:         cfg,
		queryRunner: deps.QueryRunner,
	}
}

// Run starts the BRPop event loop, processing messages until ctx is cancelled.
func (w *EmailWorker[T]) Run(ctx context.Context) {
	for {
		message, skip, stop := nextMessage(ctx, w.redisClient, w.cfg.EventType, w.logger)
		if stop {
			return
		}
		if skip {
			continue
		}

		start := time.Now()
		payload, key, msgErr := w.handleMessage(ctx, message)
		if msgErr != nil {
			w.handleMessageError(ctx, message, msgErr)
			w.metrics.ObserveMessage(w.cfg.Name, messageErrorResult(msgErr), time.Since(start))
			continue
		}

		result := w.processAndHandleFailure(ctx, payload, key)
		w.metrics.ObserveMessage(w.cfg.Name, result, time.Since(start))
	}
}

func (w *EmailWorker[T]) attachMetrics(m *metrics.WorkerMetrics) {
	w.metrics = m
	if w.dlq != nil {
		w.dlq.metrics = m
	}
}

func (w *EmailWorker[T]) metricName() string { return w.cfg.Name }

// handleMessageError keeps a message that could not be taken up: a duplicate is skipped, an invalid payload goes to the DLQ
// as terminal without its content (it may carry a token), any other failure goes there with the payload for a retry.
func (w *EmailWorker[T]) handleMessageError(ctx context.Context, raw string, err error) {
	if errors.Is(err, errAlreadyProcessed) {
		return
	}

	w.logger.Error(err, nil)
	ctx, cancel := settleContext(ctx)
	defer cancel()

	if errors.Is(err, errInvalidPayload) {
		w.dlq.Write(ctx, w.cfg.EventType, w.cfg.AggregationType, invalidPayloadSummary(raw), err, dlqMaxAttempts)
		return
	}

	// The idempotency check failed: the message itself is fine, so it goes back to the queue, secret included.
	if w.requeue(ctx, []byte(raw)) {
		waitAfterBRPopError(ctx, brpopErrorBackoff)
		return
	}

	payload, attempts := w.rawDLQPayload(raw)
	w.dlq.Write(ctx, w.cfg.EventType, w.cfg.AggregationType, payload, err, attempts)
}

// rawDLQPayload is what a message that could not be taken up leaves in the DLQ: the message itself for a retry, except
// for payloads with a one-time secret, which are stored redacted and terminal.
func (w *EmailWorker[T]) rawDLQPayload(raw string) (payload any, attempts int) {
	var parsed T
	if json.Unmarshal([]byte(raw), &parsed) == nil {
		if r, ok := any(parsed).(redactable); ok {
			return r.Redacted(), dlqMaxAttempts
		}
	}

	return json.RawMessage(raw), 0
}

// invalidPayloadSummary describes a rejected message without storing it: a size and a hash identify it, and the
// error message says why it was rejected.
func invalidPayloadSummary(raw string) map[string]any {
	sum := sha256.Sum256([]byte(raw))

	return map[string]any{"invalid_payload": true, "bytes": len(raw), "sha256": hex.EncodeToString(sum[:])}
}

// keepIdempotencyKey marks the message done for the whole duplicate-protection window (SET also recreates an expired
// key); a failure is only logged and the key expires after the shorter processing time.
func (w *EmailWorker[T]) keepIdempotencyKey(ctx context.Context, key string) {
	if err := w.redisClient.Set(ctx, key, "done", idempotencyDoneTTL).Err(); err != nil {
		w.logger.Error(fmt.Errorf("%s: idempotency key finalize: %w", w.cfg.EventType, err), nil)
	}
}

// settleContext returns a context that survives shutdown for the bookkeeping that follows a send (notification
// record, idempotency key, DLQ write), so a SIGTERM mid-send does not lose it.
func settleContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
}

// send renders and sends one email with the attachments Config.Attachments builds for it.
func (w *EmailWorker[T]) send(ctx context.Context, payload T) error {
	var files []string
	if w.cfg.Attachments != nil {
		paths, cleanup, err := w.cfg.Attachments(ctx, w.queryRunner, payload)
		if err != nil {
			return fmt.Errorf("%s: attachments: %w", w.cfg.EventType, err)
		}
		defer cleanup()

		files = paths
	}

	start := time.Now()
	err := sendEmail(payload, w.mailer, w.cfg.SchemaFields, w.baseURL, w.cfg.Schema, files)
	w.metrics.ObserveMailerSend(time.Since(start))

	return err
}

// processAndHandleFailure: opted out -> record skipped; otherwise retry.Do (3x, backoff) -> record sent, or
// still failing -> record failed + DLQ write + Del(key). The records are written only when NotificationKind is set.
// It returns the result for the metrics.
func (w *EmailWorker[T]) processAndHandleFailure(ctx context.Context, payload *T, key string) string {
	enabled, err := w.emailEnabled(ctx, *payload)
	if err != nil {
		w.moveToDLQ(ctx, payload, key, err)
		return metrics.ResultFailed
	}
	if !enabled {
		w.settle(ctx, payload, key, deliverySkipped)
		return metrics.ResultSkipped
	}

	attempts := 0
	err = retry.Do(ctx, attemptsCount, func() error {
		attempts++
		return w.send(ctx, *payload)
	})
	w.metrics.AddRetries(w.cfg.Name, attempts-1)
	if err != nil && ctx.Err() != nil && w.requeueOnShutdown(ctx, payload, key) {
		return metrics.ResultFailed
	}
	if err != nil {
		w.moveToDLQ(ctx, payload, key, err)
		return metrics.ResultFailed
	}

	w.settle(ctx, payload, key, deliverySent)

	return metrics.ResultSuccess
}

// requeue puts a message back at the head of its queue and reports whether Redis took it.
func (w *EmailWorker[T]) requeue(ctx context.Context, message []byte) bool {
	if err := w.redisClient.RPush(ctx, w.cfg.EventType, message).Err(); err != nil {
		w.logger.Error(fmt.Errorf("%s: requeue: %w", w.cfg.EventType, err), nil)
		return false
	}

	return true
}

// requeueOnShutdown returns a message whose send was cut off by shutdown, so the next start delivers it instead of
// leaving it in the DLQ, where a one-time secret is redacted and lost.
func (w *EmailWorker[T]) requeueOnShutdown(ctx context.Context, payload *T, key string) bool {
	ctx, cancel := settleContext(ctx)
	defer cancel()

	message, err := json.Marshal(payload)
	if err != nil {
		return false
	}
	if err = w.redisClient.Del(ctx, key).Err(); err != nil {
		w.logger.Error(fmt.Errorf("%s: idempotency key cleanup: %w", w.cfg.EventType, err), nil)
		return false
	}

	return w.requeue(ctx, message)
}

// settle records the outcome and keeps the idempotency key, on a context that outlives shutdown.
func (w *EmailWorker[T]) settle(ctx context.Context, payload *T, key, status string) {
	ctx, cancel := settleContext(ctx)
	defer cancel()

	w.recordNotification(ctx, *payload, status)
	w.keepIdempotencyKey(ctx, key)
}

// moveToDLQ records the failed email, writes the payload to failed_jobs and clears the idempotency key so a DLQ requeue
// isn't skipped as "already processed"; when nothing was stored the key stays.
func (w *EmailWorker[T]) moveToDLQ(ctx context.Context, payload *T, key string, err error) {
	w.logger.Error(err, nil)
	ctx, cancel := settleContext(ctx)
	defer cancel()

	w.recordNotification(ctx, *payload, deliveryFailed)
	if dlqErr := w.dlq.Persist(ctx, w.cfg.EventType, w.cfg.AggregationType, payload, err, attemptsCount); dlqErr != nil {
		w.logger.Error(dlqErr, nil)
		return
	}
	if delErr := w.redisClient.Del(ctx, key).Err(); delErr != nil {
		w.logger.Error(fmt.Errorf("%s: idempotency key cleanup: %w", w.cfg.EventType, delErr), nil)
	}
}

// emailEnabled reports whether the recipient opted in to this email; a mandatory email (no PrefField) is always on.
func (w *EmailWorker[T]) emailEnabled(ctx context.Context, payload T) (bool, error) {
	if w.cfg.PrefField == nil {
		return true, nil
	}

	preferences, err := w.getPreferences(ctx, w.cfg.RecipientID(payload))
	if err != nil {
		return false, err
	}

	return w.cfg.PrefField(preferences), nil
}

// notificationDataProvider is implemented by payloads that say what notifications.payload_json may keep of them.
type notificationDataProvider interface {
	NotificationData() map[string]any
}

// notificationData is the minimal projection stored with a notification: never the whole payload, which holds the
// recipient's address, names and free text.
func notificationData(payload any) map[string]any {
	if p, ok := payload.(notificationDataProvider); ok {
		return p.NotificationData()
	}

	return map[string]any{}
}

// recordNotification writes the email outcome to notifications; a failure is only logged, the email decision is already made.
func (w *EmailWorker[T]) recordNotification(ctx context.Context, payload T, status string) {
	if w.cfg.NotificationKind == "" {
		return
	}

	data, err := json.Marshal(notificationData(payload))
	if err != nil {
		w.logger.Error(fmt.Errorf("%s: record notification: marshal: %w", w.cfg.EventType, err), nil)
		return
	}

	var sentAt *time.Time
	if status == deliverySent {
		now := time.Now()
		sentAt = &now
	}

	if _, err = w.queryRunner.Exec(ctx, queryInsertEmailNotification,
		w.cfg.RecipientID(payload), w.cfg.NotificationKind, status, string(data), sentAt); err != nil {
		w.logger.Error(fmt.Errorf("%s: record notification: %w", w.cfg.EventType, err), nil)
	}
}

func (w *EmailWorker[T]) handleMessage(ctx context.Context, message string) (result *T, idempotencyKey string, _ error) {
	var payload T
	if err := json.Unmarshal([]byte(message), &payload); err != nil {
		return nil, "", invalidPayloadError{fmt.Errorf("%s: unmarshal: %w", w.cfg.EventType, err)}
	}
	if err := ValidatePayload(w.cfg.Name, payload); err != nil {
		return nil, "", invalidPayloadError{err}
	}

	// SetNX: dedupe against the same payload reappearing later (e.g. DLQ requeue) — not
	// concurrent workers, BRPop already hands each element to exactly one caller.
	key := GenerateIdempotencyKey(w.cfg.Name, payload)
	ok, err := w.redisClient.SetNX(ctx, key, 1, idempotencyProcessingTTL).Result()
	if err != nil {
		return nil, "", fmt.Errorf("%s: idempotency check: %w", w.cfg.EventType, err)
	}
	if !ok {
		return nil, "", errAlreadyProcessed
	}
	return &payload, key, nil
}

// nextMessage blocks for the oldest message on eventType (publishers push left, so it pops right); skip means try again, stop means the context is done.
func nextMessage(ctx context.Context, client *redis.Client, eventType string, jsonLogger *logger.Logger) (message string, skip, stop bool) {
	result, err := client.BRPop(ctx, 5*time.Second, eventType).Result()
	skip, stop = handleRunBRPopErrors(err, eventType, jsonLogger)
	if skip && err != nil && !errors.Is(err, redis.Nil) {
		waitAfterBRPopError(ctx, brpopErrorBackoff)
	}
	if skip || stop {
		return "", skip, stop
	}

	// Defensive: a successful BRPOP returns exactly [key, value]; this trips only if the client library breaks that.
	if len(result) < 2 {
		jsonLogger.Error(fmt.Errorf("%s: BRPop: unexpected result length %d, want 2", eventType, len(result)), nil)
		return "", true, false
	}

	return result[1], false, false
}

// brpopErrorBackoff is the pause after a failed BRPop, so a Redis outage is not retried in a tight loop.
const brpopErrorBackoff = time.Second

func waitAfterBRPopError(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func handleRunBRPopErrors(err error, eventType string, jsonLogger *logger.Logger) (shouldContinue, shouldReturn bool) {
	if errors.Is(err, redis.Nil) {
		return true, false
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return false, true
		}
		jsonLogger.Error(fmt.Errorf("%s: BRPop: %w", eventType, err), nil)
		return true, false
	}

	return false, false
}
