package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	admindomain "learnflow_backend/internal/admin/domain"
	articledomain "learnflow_backend/internal/article/domain"
	contentdomain "learnflow_backend/internal/content/domain"
	coursedomain "learnflow_backend/internal/courses/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/infrastructure/metrics"
	"learnflow_backend/internal/infrastructure/retry"
	"slices"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// queryRecipientsBase is the SELECT/FROM shared by every recipient query; only the JOIN and WHERE differ.
	queryRecipientsBase = `
		SELECT u.id FROM users u
	`

	activeUserFilter = `u.deleted_at IS NULL AND u.status = 'active'`

	// queryPlatformRecipients (platform and article announcements) honours email_on_announcement; no row means opted in.
	// Course and content announcements are mandatory, so their queries do not read notification_preferences.
	queryPlatformRecipients = queryRecipientsBase + `
		LEFT JOIN notification_preferences np ON np.user_id = u.id
		WHERE COALESCE(np.email_on_announcement, true) AND ` + activeUserFilter + `
	`

	queryContentRecipients = queryRecipientsBase + `
		JOIN user_content_access uca ON uca.user_id = u.id
		WHERE uca.content_item_id = $1 AND uca.status = 'active'
		AND (uca.expires_at IS NULL OR uca.expires_at > now()) AND ` + activeUserFilter + `

		UNION

	` + queryRecipientsBase + `
		JOIN user_course_access uca ON uca.user_id = u.id
		JOIN course_content_items cci ON cci.course_id = uca.course_id
		WHERE cci.content_item_id = $1 AND uca.status = 'active'
		AND (uca.expires_at IS NULL OR uca.expires_at > now()) AND ` + activeUserFilter + `
	`

	queryCourseRecipients = queryRecipientsBase + `
		JOIN user_course_access uca ON uca.user_id = u.id
		WHERE uca.course_id = $1 AND uca.status = 'active'
		AND (uca.expires_at IS NULL OR uca.expires_at > now()) AND ` + activeUserFilter + `
	`

	// queryInsertAnnouncementDelivery inserts a delivery row for every recipient of the given recipient query in one
	// statement: %s is that query, %d the position of the announcement id (last, after the query's own arguments).
	queryInsertAnnouncementDelivery = `
		INSERT INTO announcement_email_deliveries (user_id, announcement_id)
		SELECT r.id, $%d::uuid FROM (%s) r
		ON CONFLICT (user_id, announcement_id) DO NOTHING
	`
)

var errNotEmailAnnouncement = errors.New("is not email")

// entityConfig bundles, per EntityType, everything both buildRecipientQuery and
// checkEntityExists need — one lookup instead of two parallel switches over the same enum.
type entityConfig struct {
	checkExists      func(ctx context.Context, id string) (bool, error)
	recipientSQL     string
	takesEntityIDArg bool
}

// AnnouncementFanOutWorker pops "announcement.approved", resolves the recipients for the announcement's
// EntityType and bulk-inserts announcement_email_deliveries rows (status='pending').
type AnnouncementFanOutWorker struct {
	txRunner
	redisClient      *redis.Client
	logger           *logger.Logger
	eventType        string
	aggregationType  string
	dlq              *DLQWriter
	announcementRepo admindomain.AnnouncementRepository
	entityConfigs    map[admindomain.EntityType]entityConfig
	metrics          *metrics.WorkerMetrics
}

// NewAnnouncementFanOutWorker returns an AnnouncementFanOutWorker wired with the given
// dependencies, ready to Run.
func NewAnnouncementFanOutWorker(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	announcementRepo admindomain.AnnouncementRepository,
	contentRepo contentdomain.ContentRepository,
	courseRepo coursedomain.CourseRepository,
	articleRepo articledomain.ArticleRepository,
) *AnnouncementFanOutWorker {
	return &AnnouncementFanOutWorker{
		txRunner:         txRunner{db: queryRunner},
		redisClient:      redisClient,
		logger:           jsonLogger,
		eventType:        string(events.EventAnnouncementApprove),
		aggregationType:  string(events.AggregationTypeAnnouncement),
		dlq:              NewDLQ(queryRunner, jsonLogger),
		announcementRepo: announcementRepo,
		entityConfigs: map[admindomain.EntityType]entityConfig{
			admindomain.ArticleEntityType: {
				checkExists:  articleRepo.CheckIfArticleExistsByID,
				recipientSQL: queryPlatformRecipients,
			},
			admindomain.ContentEntityType: {
				checkExists:      contentRepo.CheckIfContentItemExistsByID,
				recipientSQL:     queryContentRecipients,
				takesEntityIDArg: true,
			},
			admindomain.CourseEntityType: {
				checkExists:      courseRepo.CheckIfCourseExistsByID,
				recipientSQL:     queryCourseRecipients,
				takesEntityIDArg: true,
			},
		},
	}
}

// Run starts the BLPop event loop, processing messages until ctx is cancelled.
func (w *AnnouncementFanOutWorker) Run(ctx context.Context) {
	for {
		message, skip, stop := nextMessage(ctx, w.redisClient, w.eventType, w.logger)
		if stop {
			return
		}
		if skip {
			continue
		}

		start := time.Now()
		payload, announcement, key, msgErr := w.parseMessage(ctx, message)
		if msgErr != nil {
			w.handleMessageError(ctx, message, msgErr)
			w.metrics.ObserveMessage(nameAnnouncementFanOut, messageErrorResult(msgErr), time.Since(start))
			continue
		}

		result := w.processAndHandleFailure(ctx, payload, announcement, key)
		w.metrics.ObserveMessage(nameAnnouncementFanOut, result, time.Since(start))
	}
}

func (w *AnnouncementFanOutWorker) attachMetrics(m *metrics.WorkerMetrics) {
	w.metrics = m
	if w.dlq != nil {
		w.dlq.metrics = m
	}
}

func (w *AnnouncementFanOutWorker) metricName() string { return nameAnnouncementFanOut }

func (w *AnnouncementFanOutWorker) parseMessage(ctx context.Context, message string) (*events.AnnouncementPayload, *admindomain.Announcement, string, error) {
	var payload events.AnnouncementPayload
	if err := json.Unmarshal([]byte(message), &payload); err != nil {
		return nil, nil, "", invalidPayloadError{fmt.Errorf("%s: unmarshal: %w", w.eventType, err)}
	}
	announcement, err := w.validatePayload(ctx, payload)
	if err != nil {
		return nil, nil, "", err
	}

	if !slices.Contains(announcement.Channels, admindomain.EmailChannel) {
		return nil, nil, "", errNotEmailAnnouncement
	}

	key := generateIdempotencyKey(payload)
	ok, err := w.redisClient.SetNX(ctx, key, "processing", fanOutLeaseTTL).Result()
	if err != nil {
		return nil, nil, "", fmt.Errorf("%s: idempotency check: %w", w.eventType, err)
	}
	if !ok {
		return nil, nil, "", errAlreadyProcessed
	}
	return &payload, announcement, key, nil
}

func (w *AnnouncementFanOutWorker) validatePayload(ctx context.Context, p events.AnnouncementPayload) (*admindomain.Announcement, error) {
	if p.AnnouncementID == "" {
		return nil, invalidPayloadError{errors.New("worker.validatePayload: invalid payload: missing fields: AnnouncementID")}
	}

	announcement, err := w.fetchAnnouncement(ctx, p.AnnouncementID)
	if err != nil {
		return nil, err
	}

	err = w.checkEntityExists(ctx, announcement)
	if err != nil {
		return nil, err
	}

	return announcement, nil
}

// fetchAnnouncement loads the announcement by ID, mapping "not found" to an error.
func (w *AnnouncementFanOutWorker) fetchAnnouncement(ctx context.Context, id string) (*admindomain.Announcement, error) {
	announcement, err := w.announcementRepo.GetAnnouncementByID(ctx, id)
	if errors.Is(err, admindomain.ErrAnnouncementNotFound) {
		return nil, invalidPayloadError{fmt.Errorf("worker.fetchAnnouncement: invalid payload: announcement with id %s doesn't exist", id)}
	}
	if err != nil {
		return nil, fmt.Errorf("worker.fetchAnnouncement: %w", err)
	}

	return announcement, nil
}

// checkEntityExists verifies that the course, content item or article a scoped announcement links to still exists;
// platform-wide announcements (EntityType == nil) have nothing to check.
func (w *AnnouncementFanOutWorker) checkEntityExists(ctx context.Context, announcement *admindomain.Announcement) error {
	if announcement.EntityType == nil {
		return nil
	}

	cfg, ok := w.entityConfigs[*announcement.EntityType]
	if !ok {
		return invalidPayloadError{fmt.Errorf("worker.checkEntityExists: invalid payload: invalid announcement entity type %s", *announcement.EntityType)}
	}

	if announcement.EntityID == nil {
		return invalidPayloadError{fmt.Errorf("worker.checkEntityExists: invalid payload: %s announcement without an entity id", *announcement.EntityType)}
	}

	exists, err := cfg.checkExists(ctx, *announcement.EntityID)
	if err != nil {
		return fmt.Errorf("worker.checkEntityExists: %w", err)
	}

	if !exists {
		return invalidPayloadError{fmt.Errorf("worker.checkEntityExists: invalid payload: such %s with id %s doesn't exist", *announcement.EntityType, *announcement.EntityID)}
	}

	return nil
}

// handleMessageError keeps an announcement event that could not be taken up: duplicates and non-email announcements are
// skipped, an invalid payload goes to the DLQ as terminal without its content, any other (transient) failure goes there
// with the payload for a retry.
func (w *AnnouncementFanOutWorker) handleMessageError(ctx context.Context, raw string, err error) {
	if errors.Is(err, errAlreadyProcessed) || errors.Is(err, errNotEmailAnnouncement) {
		return
	}

	w.logger.Error(err, nil)
	ctx, cancel := settleContext(ctx)
	defer cancel()

	if errors.Is(err, errInvalidPayload) {
		w.dlq.Write(ctx, w.eventType, w.aggregationType, invalidPayloadSummary(raw), err, dlqMaxAttempts)
		return
	}

	w.dlq.Write(ctx, w.eventType, w.aggregationType, json.RawMessage(raw), err, 0)
}

// moveToDLQ writes the failed fan-out to failed_jobs and clears the idempotency key so a requeue is not skipped;
// when nothing was stored the key stays. The context outlives shutdown, which would otherwise lose both.
func (w *AnnouncementFanOutWorker) moveToDLQ(ctx context.Context, payload *events.AnnouncementPayload, key string, err error) {
	w.logger.Error(err, nil)
	ctx, cancel := settleContext(ctx)
	defer cancel()

	if dlqErr := w.dlq.Persist(ctx, w.eventType, w.aggregationType, payload, err, attemptsCount); dlqErr != nil {
		w.logger.Error(dlqErr, nil)
		return
	}
	if delErr := w.redisClient.Del(ctx, key).Err(); delErr != nil {
		w.logger.Error(fmt.Errorf("%s: idempotency key cleanup: %w", w.eventType, delErr), nil)
	}
}

// fanOutLeaseTTL is how long a crashed fan-out blocks a replay of the same announcement; a completed
// fan-out extends the key to fanOutDoneTTL.
const (
	fanOutLeaseTTL = 10 * time.Minute
	fanOutDoneTTL  = 24 * time.Hour
)

// processAndHandleFailure fans the announcement out; the bookkeeping after it survives shutdown.
func (w *AnnouncementFanOutWorker) processAndHandleFailure(ctx context.Context, payload *events.AnnouncementPayload, announcement *admindomain.Announcement, key string) string {
	attempts := 0
	err := retry.Do(ctx, attemptsCount, func() error {
		attempts++
		return w.fanOut(ctx, announcement)
	})
	w.metrics.AddRetries(nameAnnouncementFanOut, attempts-1)
	if err != nil {
		w.moveToDLQ(ctx, payload, key, err)
		return metrics.ResultFailed
	}

	settleCtx, cancel := settleContext(ctx)
	defer cancel()

	if setErr := w.redisClient.Set(settleCtx, key, "done", fanOutDoneTTL).Err(); setErr != nil {
		w.logger.Error(fmt.Errorf("%s: idempotency key finalize: %w", w.eventType, setErr), nil)
	}

	return metrics.ResultSuccess
}

func generateIdempotencyKey(p events.AnnouncementPayload) string {
	return fmt.Sprintf("announcement:approved:%s", p.AnnouncementID)
}

// fanOut gives every recipient a pending delivery row with one INSERT … SELECT, so no recipient list is held in memory.
// ON CONFLICT DO NOTHING makes a retried fanOut safe.
func (w *AnnouncementFanOutWorker) fanOut(ctx context.Context, p *admindomain.Announcement) error {
	recipientSQL, args, err := w.buildRecipientQuery(p)
	if err != nil {
		return fmt.Errorf("worker.fanOut: %w", err)
	}

	args = append(args, p.ID)
	query := fmt.Sprintf(queryInsertAnnouncementDelivery, len(args), recipientSQL)
	if _, err = w.queryRunner(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("worker.fanOut: %w", err)
	}

	return nil
}

// buildRecipientQuery picks the recipient SQL and its args together: platform/article queries take none,
// course/content queries take EntityID as $1.
func (w *AnnouncementFanOutWorker) buildRecipientQuery(p *admindomain.Announcement) (query string, args []any, err error) {
	if p.EntityType == nil {
		return queryPlatformRecipients, nil, nil
	}

	cfg, ok := w.entityConfigs[*p.EntityType]
	if !ok {
		return "", nil, errors.New("worker.buildRecipientQuery: entity type is not valid")
	}

	if cfg.takesEntityIDArg {
		return cfg.recipientSQL, []any{p.EntityID}, nil
	}
	return cfg.recipientSQL, nil, nil
}
