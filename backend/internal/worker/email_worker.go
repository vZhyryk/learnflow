package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/infrastructure/retry"
	"learnflow_backend/internal/shared/repository"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
)

const (
	attemptsCount = 3

	getNotificationPreferencesSQL = `
		SELECT email_on_support_reply, email_on_support_message, email_on_announcement
		FROM notification_preferences
		WHERE user_id = $1
	`

	insertEmailNotificationSQL = `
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

	// NotificationKind turns on the notification flow: every outcome is recorded in notifications. Empty for
	// account emails, which are not recorded.
	// PrefField is set only for opt-out emails: the recipient's flag is checked before sending and a refusal is
	// recorded as skipped. Nil means the email is mandatory and always goes out.
	NotificationKind string
	RecipientID      func(p T) string
	PrefField        func(*notificationPreferences) bool
}

// EmailWorker is a generic Redis BLPop consumer that validates, deduplicates, and
// processes email events. Every email-sending worker is just this type instantiated
// with a different payload T + Config[T] (EventType/Name/Schema/SchemaFields) — see
// NewEmailVerificationWorker, NewEmailChangeWorker, NewPasswordResetWorker,
// NewRegistrationAttemptsWorker, NewAccountRecoveryWorker.
type EmailWorker[T requiredFielder] struct {
	redisClient *redis.Client
	logger      *logger.Logger
	mailer      Mailer
	dlq         *DLQWriter
	baseURL     string
	cfg         Config[T]
	queryRunner db.QueryRunner
}

// getPreferences reads the user's email opt-ins; a user without a preferences row gets the column defaults (all on).
func (w *EmailWorker[T]) getPreferences(ctx context.Context, userID string) (*notificationPreferences, error) {
	preferences, err := scanPreferences(w.queryRunner.QueryRow(ctx, getNotificationPreferencesSQL, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultNotificationPreferences(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: get notification preferences: %w", w.cfg.EventType, err)
	}

	return preferences, nil
}

// NewEmailWorker returns an EmailWorker wired with the provided dependencies and config.
func NewEmailWorker[T requiredFielder](
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
	cfg Config[T],
) *EmailWorker[T] {
	return &EmailWorker[T]{
		redisClient: redisClient,
		logger:      jsonLogger,
		mailer:      m,
		dlq:         NewDLQ(queryRunner, jsonLogger),
		baseURL:     baseURL,
		cfg:         cfg,
		queryRunner: queryRunner,
	}
}

// notificationKind returns the notifications.kind this worker records, or "" when it records nothing.
func (w *EmailWorker[T]) notificationKind() string {
	return w.cfg.NotificationKind
}

// optOut reports whether the recipient can turn this email off, i.e. whether a preference flag is checked before sending.
func (w *EmailWorker[T]) optOut() bool {
	return w.cfg.PrefField != nil
}

// meta returns the Redis list key the worker consumes and its unique config name.
func (w *EmailWorker[T]) meta() (eventType, name string) {
	return w.cfg.EventType, w.cfg.Name
}

// Run starts the BLPop event loop, processing messages until ctx is cancelled.
func (w *EmailWorker[T]) Run(ctx context.Context) {
	for {
		result, err := w.redisClient.BLPop(ctx, 5*time.Second, w.cfg.EventType).Result()
		isCont, isRet := handleRunBLPopErrors(err, w.cfg.EventType, w.logger)
		if isCont {
			continue
		}

		if isRet {
			return
		}

		// Defensive: a successful (err == nil) BLPOP is guaranteed by the Redis
		// protocol to return exactly [key, value] — this only trips if that
		// contract is ever violated (e.g. a client/library change).
		if len(result) < 2 {
			w.logger.Error(fmt.Errorf("%s: BLPop: unexpected result length %d, want 2", w.cfg.EventType, len(result)), nil)
			continue
		}

		payload, key, msgErr := w.handleMessage(ctx, result[1])
		if errors.Is(msgErr, errAlreadyProcessed) {
			continue
		}
		if msgErr != nil {
			w.logger.Error(msgErr, nil)
			continue
		}

		w.processAndHandleFailure(ctx, payload, key)
	}
}

// processAndHandleFailure: opted out -> record skipped; otherwise retry.Do (3x, backoff) -> record sent, or
// still failing -> record failed + DLQ write + Del(key). The records are written only when NotificationKind is set.
func (w *EmailWorker[T]) processAndHandleFailure(ctx context.Context, payload *T, key string) {
	enabled, err := w.emailEnabled(ctx, *payload)
	if err != nil {
		w.moveToDLQ(ctx, payload, key, err)
		return
	}
	if !enabled {
		w.recordNotification(ctx, *payload, deliverySkipped)
		return
	}

	if err = retry.Do(ctx, attemptsCount, func() error {
		return HandleProcess(*payload, w.mailer, w.cfg.SchemaFields, w.baseURL, w.cfg.Schema)
	}); err != nil {
		w.moveToDLQ(ctx, payload, key, err)
		return
	}

	w.recordNotification(ctx, *payload, deliverySent)
}

// moveToDLQ records the failed email, writes the payload to failed_jobs and clears the idempotency key
// so a later DLQ requeue of this payload isn't skipped as "already processed".
func (w *EmailWorker[T]) moveToDLQ(ctx context.Context, payload *T, key string, err error) {
	w.logger.Error(err, nil)
	if ctx.Err() != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
	}

	w.recordNotification(ctx, *payload, deliveryFailed)
	w.dlq.Write(ctx, w.cfg.EventType, w.cfg.AggregationType, payload, err, attemptsCount)
	if delErr := w.redisClient.Del(ctx, key).Err(); delErr != nil {
		w.logger.Error(fmt.Errorf("%s: idempotency key cleanup: %w", w.cfg.EventType, delErr), nil)
	}
}

// emailEnabled reports whether the recipient opted in to this email; without NotificationKind it is always true.
func (w *EmailWorker[T]) emailEnabled(ctx context.Context, payload T) (bool, error) {
	if w.cfg.NotificationKind == "" || w.cfg.PrefField == nil {
		return true, nil
	}

	preferences, err := w.getPreferences(ctx, w.cfg.RecipientID(payload))
	if err != nil {
		return false, err
	}

	return w.cfg.PrefField(preferences), nil
}

// recordNotification writes the email outcome to notifications; a failure is only logged, the email decision is already made.
func (w *EmailWorker[T]) recordNotification(ctx context.Context, payload T, status string) {
	if w.cfg.NotificationKind == "" {
		return
	}

	data, err := json.Marshal(payload)
	if err != nil {
		w.logger.Error(fmt.Errorf("%s: record notification: marshal: %w", w.cfg.EventType, err), nil)
		return
	}

	var sentAt *time.Time
	if status == deliverySent {
		now := time.Now()
		sentAt = &now
	}

	if _, err = w.queryRunner.Exec(ctx, insertEmailNotificationSQL,
		w.cfg.RecipientID(payload), w.cfg.NotificationKind, status, string(data), sentAt); err != nil {
		w.logger.Error(fmt.Errorf("%s: record notification: %w", w.cfg.EventType, err), nil)
	}
}

func (w *EmailWorker[T]) handleMessage(ctx context.Context, message string) (result *T, idempotencyKey string, _ error) {
	var payload T
	if err := json.Unmarshal([]byte(message), &payload); err != nil {
		return nil, "", fmt.Errorf("%s: unmarshal: %w", w.cfg.EventType, err)
	}
	if err := ValidatePayload(w.cfg.Name, payload); err != nil {
		return nil, "", err
	}

	// SetNX: dedupe against the same payload reappearing later (e.g. DLQ requeue) — not
	// concurrent workers, BLPop already hands each element to exactly one caller.
	key := GenerateIdempotencyKey(w.cfg.Name, payload)
	ok, err := w.redisClient.SetNX(ctx, key, 1, 24*time.Hour).Result()
	if err != nil {
		return nil, "", fmt.Errorf("%s: idempotency check: %w", w.cfg.EventType, err)
	}
	if !ok {
		return nil, "", errAlreadyProcessed
	}
	return &payload, key, nil
}

func handleRunBLPopErrors(err error, eventType string, jsonLogger *logger.Logger) (shouldContinue, shouldReturn bool) {
	if errors.Is(err, redis.Nil) {
		return true, false
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return false, true
		}
		jsonLogger.Error(fmt.Errorf("%s: BLPop: %w", eventType, err), nil)
		return true, false
	}

	return false, false
}
