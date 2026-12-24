//go:build integration

package worker

import (
	"context"
	"testing"
	"time"

	"learnflow_backend/internal/infrastructure/db"

	"github.com/jackc/pgx/v5"
)

const insertTestAnnouncementSQL = `
	INSERT INTO announcements (title, body, created_by_user_id)
	VALUES ('Integration Test Announcement', 'body', $1)
	RETURNING id`

const insertAnnouncementDeliverySQL = `
	INSERT INTO announcement_email_deliveries (user_id, announcement_id, status, updated_at)
	VALUES ($1, $2, $3, COALESCE($4::timestamptz, now()))
	RETURNING id`

func insertTestAnnouncement(t *testing.T, q db.QueryRunner, createdByUserID string) string {
	t.Helper()

	var id string
	if err := q.QueryRow(context.Background(), insertTestAnnouncementSQL, createdByUserID).Scan(&id); err != nil {
		t.Fatalf("insertTestAnnouncement: %v", err)
	}
	return id
}

// insertAnnouncementDelivery inserts a delivery row; a nil updatedAt keeps the column default.
func insertAnnouncementDelivery(t *testing.T, q db.QueryRunner, announcementID, userID, status string, updatedAt *time.Time) string {
	t.Helper()

	var id string
	if err := q.QueryRow(context.Background(), insertAnnouncementDeliverySQL, userID, announcementID, status, updatedAt).Scan(&id); err != nil {
		t.Fatalf("insertAnnouncementDelivery: %v", err)
	}
	return id
}

func insertUserProfile(ctx context.Context, t *testing.T, tx pgx.Tx, userID, firstName string) {
	t.Helper()

	_, err := tx.Exec(ctx, `INSERT INTO user_profiles (user_id, first_name) VALUES ($1, $2)`, userID, firstName)
	if err != nil {
		t.Fatalf("insertUserProfile: %v", err)
	}
}

func insertNotificationPreferences(ctx context.Context, t *testing.T, tx pgx.Tx, userID string, emailOnAnnouncement, emailOnSupportMessage bool) {
	t.Helper()

	_, err := tx.Exec(ctx,
		`INSERT INTO notification_preferences (user_id, email_on_announcement, email_on_support_message) VALUES ($1, $2, $3)`,
		userID, emailOnAnnouncement, emailOnSupportMessage,
	)
	if err != nil {
		t.Fatalf("insertNotificationPreferences: %v", err)
	}
}
