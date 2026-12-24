package testutil

import (
	"context"
	"testing"
	"time"

	"learnflow_backend/internal/infrastructure/db"
)

const (
	defaultAccessType   = "admin_granted"
	defaultAccessStatus = "active"
)

const grantCourseAccessSQL = `
	INSERT INTO user_course_access (user_id, course_id, access_type, status, created_at, granted_at, expires_at)
	VALUES ($1, $2, $3, $4, COALESCE($5::timestamptz, now()), COALESCE($6::timestamptz, now()), $7)`

const grantContentAccessSQL = `
	INSERT INTO user_content_access (user_id, content_item_id, access_type, status, created_at, granted_at, expires_at)
	VALUES ($1, $2, $3, $4, COALESCE($5::timestamptz, now()), COALESCE($6::timestamptz, now()), $7)`

const linkContentItemToCourseSQL = `
	INSERT INTO course_content_items (course_id, content_item_id, position, is_required)
	VALUES ($1, $2, $3, $4)`

// AccessGrant overrides the defaults of GrantCourseAccess/GrantContentAccess. The zero
// value is an active admin_granted access starting now with no expiry. Set all three
// times together for past-dated rows: the schema requires created_at <= granted_at < expires_at.
type AccessGrant struct {
	AccessType string
	Status     string
	CreatedAt  *time.Time
	GrantedAt  *time.Time
	ExpiresAt  *time.Time
}

func (g AccessGrant) accessType() string {
	if g.AccessType == "" {
		return defaultAccessType
	}
	return g.AccessType
}

func (g AccessGrant) status() string {
	if g.Status == "" {
		return defaultAccessStatus
	}
	return g.Status
}

// GrantCourseAccess inserts a user_course_access row for userID and courseID.
func GrantCourseAccess(t *testing.T, q db.QueryRunner, userID, courseID string, g AccessGrant) {
	t.Helper()

	execFixture(t, q, "GrantCourseAccess", grantCourseAccessSQL,
		userID, courseID, g.accessType(), g.status(), g.CreatedAt, g.GrantedAt, g.ExpiresAt)
}

// GrantContentAccess inserts a user_content_access row for userID and contentItemID.
func GrantContentAccess(t *testing.T, q db.QueryRunner, userID, contentItemID string, g AccessGrant) {
	t.Helper()

	execFixture(t, q, "GrantContentAccess", grantContentAccessSQL,
		userID, contentItemID, g.accessType(), g.status(), g.CreatedAt, g.GrantedAt, g.ExpiresAt)
}

// LinkContentItemToCourse inserts a course_content_items row at the given position.
func LinkContentItemToCourse(t *testing.T, q db.QueryRunner, courseID, contentItemID string, position int, required bool) {
	t.Helper()

	execFixture(t, q, "LinkContentItemToCourse", linkContentItemToCourseSQL, courseID, contentItemID, position, required)
}

func execFixture(t *testing.T, q db.QueryRunner, name, sql string, args ...any) {
	t.Helper()

	if _, err := q.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("testutil.%s: %v", name, err)
	}
}

// InsertTestConsultationSlot stores a consultation slot of 120 minutes and returns its id; the caller owns the
// uniqueness of (consultantID, date, startTime). Use dates far in the future so other tests cannot collide.
// The consultant is made an admin, as only an admin conducts consultations.
func InsertTestConsultationSlot(t *testing.T, q db.QueryRunner, consultantID, date, startTime, status string) string {
	t.Helper()

	if _, err := q.Exec(context.Background(), `UPDATE users SET role = 'admin' WHERE id = $1`, consultantID); err != nil {
		t.Fatalf("testutil.InsertTestConsultationSlot: consultant role: %v", err)
	}

	var id string
	err := q.QueryRow(context.Background(),
		`INSERT INTO consultation_slots (consultant_id, date, start_time, duration_minutes, status) VALUES ($1, $2, $3, 120, $4) RETURNING id`,
		consultantID, date, startTime, status).Scan(&id)
	if err != nil {
		t.Fatalf("testutil.InsertTestConsultationSlot: %v", err)
	}

	return id
}

// CountRows runs a COUNT query and returns the number.
func CountRows(t *testing.T, q db.QueryRunner, query string, args ...any) int {
	t.Helper()

	var n int
	if err := q.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("testutil.CountRows: %v", err)
	}

	return n
}

// InsertTestUserProfile stores a profile row with the given first and last name.
func InsertTestUserProfile(t *testing.T, q db.QueryRunner, userID, firstName, lastName string) {
	t.Helper()

	execFixture(t, q, "InsertTestUserProfile",
		`INSERT INTO user_profiles (user_id, first_name, last_name) VALUES ($1, $2, $3)`, userID, firstName, lastName)
}

// InsertTestConsultationBooking stores a booked slot, its brief and a booking in the given status, and returns the
// booking id; the slot time is Europe/Warsaw local time.
func InsertTestConsultationBooking(t *testing.T, q db.QueryRunner, clientID, consultantID, date, startTime, status string) string {
	t.Helper()

	slotID := InsertTestConsultationSlot(t, q, consultantID, date, startTime, "booked")

	var briefID string
	err := q.QueryRow(context.Background(),
		`INSERT INTO consultation_briefs (user_id, slot_id, goal_type, goal, context) VALUES ($1, $2, 'analyze_situation', 'goal', 'context') RETURNING id`,
		clientID, slotID).Scan(&briefID)
	if err != nil {
		t.Fatalf("testutil.InsertTestConsultationBooking: brief: %v", err)
	}

	var bookingID string
	err = q.QueryRow(context.Background(),
		`INSERT INTO consultation_bookings (brief_id, user_id, slot_id, status, scheduled_at) VALUES ($1, $2, $3, $4, ($5::date + $6::time) AT TIME ZONE 'Europe/Warsaw') RETURNING id`,
		briefID, clientID, slotID, status, date, startTime).Scan(&bookingID)
	if err != nil {
		t.Fatalf("testutil.InsertTestConsultationBooking: booking: %v", err)
	}

	return bookingID
}

// InsertTestFailedJob stores an unresolved failed_jobs row (3 attempts, empty payload) and returns its id.
func InsertTestFailedJob(t *testing.T, q db.QueryRunner, eventType, queueName, errorMessage string) string {
	t.Helper()

	var id string
	err := q.QueryRow(context.Background(),
		`INSERT INTO failed_jobs (event_type, queue_name, payload_json, error_message, attempt_count) VALUES ($1, $2, '{}', $3, 3) RETURNING id`,
		eventType, queueName, errorMessage).Scan(&id)
	if err != nil {
		t.Fatalf("testutil.InsertTestFailedJob: %v", err)
	}

	return id
}
