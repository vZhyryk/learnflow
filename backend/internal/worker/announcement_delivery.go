package worker

import (
	"encoding/json"
	"fmt"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/shared/repository"
	"time"

	"github.com/redis/go-redis/v9"
)

// NewAnnouncementDeliveryWorker returns an EmailWorker configured to handle announcement
// delivery events — Worker Б (step 5) of the announcement notification flow.
func NewAnnouncementDeliveryWorker(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[AnnouncementDeliver] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[AnnouncementDeliver]{
		EventType:       string(events.EventAnnouncementDeliver),
		AggregationType: string(events.AggregationTypeEmail),
		Name:            "announcement_delivery",
		Schema:          "announcement_delivery.html",
		SchemaFields: []SchemaField[AnnouncementDeliver]{
			{Name: "name", Value: func(p AnnouncementDeliver, _ string) string { return p.FirstName }},
			{Name: "title", Value: func(p AnnouncementDeliver, _ string) string { return p.Title }},
			{Name: "body", Value: func(p AnnouncementDeliver, _ string) string { return p.Body }},
		},
	})
}

// AnnouncementDeliveryPoller is a phantom type parameterizing Poller[T] for
// announcement_email_deliveries — step 4 of the announcement notification flow. It reads
// pending delivery rows (joined with announcements/users/user_profiles) and publishes a
// self-contained AnnouncementDeliver payload to Redis for Worker Б (AnnouncementDeliveryWorker).
type AnnouncementDeliveryPoller struct{}

const (
	querySelectAnnouncements = `
    	SELECT
			aed.id,
			aed.user_id,
			aed.announcement_id,
			COALESCE(up.first_name, 'User'),
			an.title,
			an.body,
			u.email
    	FROM announcement_email_deliveries aed
		LEFT JOIN user_profiles up ON up.user_id = aed.user_id
		LEFT JOIN announcements an ON an.id = aed.announcement_id
		LEFT JOIN users u ON u.id = aed.user_id
		WHERE aed.status = 'pending'
    	ORDER BY aed.created_at
		LIMIT 100
    	FOR UPDATE OF aed SKIP LOCKED
	`

	queryMarkAnnouncementSend = `
    	UPDATE announcement_email_deliveries
    	SET status = 'sent',
		updated_at = now()
    	WHERE id = ANY($1::uuid[])
	`

	queryMarkAnnouncementFailed = `
    	UPDATE announcement_email_deliveries
    	SET status = CASE WHEN attempt_count + 1 >= $3 THEN 'failed' ELSE 'pending' END,
		attempt_count = attempt_count + 1,
		updated_at = now(),
		last_error = $2
    	WHERE id = $1
	`
)

// AnnouncementDeliver is the self-contained, denormalized payload the delivery poller
// publishes to Redis — it also doubles as the send-time payload for
// AnnouncementDeliveryWorker (an EmailWorker[AnnouncementDeliver] instantiation).
type AnnouncementDeliver struct {
	ID             string `json:"id"`
	UserID         string `json:"user_id"`
	AnnouncementID string `json:"announcement_id"`
	FirstName      string `json:"first_name"`
	Title          string `json:"title"`
	Body           string `json:"body"`
	Email          string `json:"email"`
}

// RequiredFields lists the fields that must be valid before the email is sent.
func (p AnnouncementDeliver) RequiredFields() []events.Field {
	return []events.Field{
		{Name: "UserID", IsValid: func() bool { return p.UserID != "" }},
		{Name: "Email", IsValid: func() bool { return p.Email != "" }},
		{Name: "AnnouncementID", IsValid: func() bool { return p.AnnouncementID != "" }},
		{Name: "FirstName", IsValid: func() bool { return p.FirstName != "" }},
		{Name: "Title", IsValid: func() bool { return p.Title != "" }},
		{Name: "Body", IsValid: func() bool { return p.Body != "" }},
	}
}

// GetEmail returns the recipient address.
func (p AnnouncementDeliver) GetEmail() string {
	return p.Email
}

// GetIdempotencyKey returns the parts of the dedupe key: user and announcement.
func (p AnnouncementDeliver) GetIdempotencyKey() []string {
	return []string{p.UserID, p.AnnouncementID}
}

func scanAnnouncementDeliveryPoller(row repository.RowScanner) (PollerEntry[AnnouncementDeliveryPoller], error) {
	var entry AnnouncementDeliver
	var pollerEntry PollerEntry[AnnouncementDeliveryPoller]
	err := row.Scan(&entry.ID, &entry.UserID, &entry.AnnouncementID, &entry.FirstName, &entry.Title, &entry.Body, &entry.Email)
	if err != nil {
		return pollerEntry, err
	}

	pollerEntry.ID = entry.ID
	pollerEntry.EventType = events.EventAnnouncementDeliver

	val, err := json.Marshal(entry)
	if err != nil {
		return pollerEntry, fmt.Errorf("scanAnnouncementDeliveryPoller: marshal: %w", err)
	}

	pollerEntry.PayloadJSON = string(val)

	return pollerEntry, nil
}

// NewAnnouncementDeliveryPoller returns a Poller that reads pending
// announcement_email_deliveries rows and publishes them to Redis, polling on a ticker
// until ctx is cancelled.
func NewAnnouncementDeliveryPoller(queryRunner db.QueryRunner, publisher events.Publisher, jsonLogger *logger.Logger, transactor Transactor) *Poller[AnnouncementDeliveryPoller] {
	return NewPoller[AnnouncementDeliveryPoller](queryRunner, publisher, jsonLogger, transactor, "announcementDeliveryPoller", 5*time.Second, 3, SQLList[AnnouncementDeliveryPoller]{
		selectSQL:      querySelectAnnouncements,
		markSuccessSQL: queryMarkAnnouncementSend,
		markFailedSQL:  queryMarkAnnouncementFailed,
		scanEntry:      scanAnnouncementDeliveryPoller,
	})
}
