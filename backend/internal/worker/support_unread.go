package worker

import (
	"context"
	"errors"
	"fmt"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"
	"time"
)

// supportUnreadAfter is how long a support message waits to be read before its recipient gets an email.
const supportUnreadAfter = 3 * time.Hour

// Marks and queues in one statement; a chat is due again once it is read. The last "email_queued_at IS NULL" guards
// concurrent runs. %[1]s picks the side, %[2]s the chats, %[3]s the recipients.
const supportUnreadTemplate = `
	WITH due AS (
		SELECT c.id AS chat_id, c.user_id
		FROM support_chats c
		WHERE %[2]s
			AND EXISTS (SELECT 1 FROM support_messages m WHERE m.chat_id = c.id AND m.sender_id %[1]s c.user_id
				AND m.read_at IS NULL AND m.created_at <= now() - make_interval(secs => $1))
			AND NOT EXISTS (SELECT 1 FROM support_messages m WHERE m.chat_id = c.id AND m.sender_id %[1]s c.user_id
				AND m.read_at IS NULL AND m.email_queued_at IS NOT NULL)
		LIMIT 100
		FOR UPDATE OF c SKIP LOCKED
	), marked AS (
		UPDATE support_messages m
		SET email_queued_at = now()
		FROM due
		WHERE m.chat_id = due.chat_id AND m.sender_id %[1]s due.user_id AND m.read_at IS NULL AND m.email_queued_at IS NULL
		RETURNING m.chat_id, m.id, m.created_at
	), batch AS (
		SELECT chat_id, count(*) AS unread, (array_agg(id ORDER BY created_at, id))[1] AS message_id
		FROM marked
		GROUP BY chat_id
	)
	INSERT INTO event_outbox (aggregate_type, aggregate_id, event_type, payload_json)
	SELECT $2, b.chat_id, $3, jsonb_build_object(
		'recipient_id', r.id, 'chat_id', b.chat_id, 'message_id', b.message_id, 'count', b.unread,
		'name', COALESCE(NULLIF(p.first_name, ''), 'there'), 'email', r.email)
	FROM batch b
	JOIN due d ON d.chat_id = b.chat_id
	JOIN users r ON %[3]s AND r.deleted_at IS NULL AND r.status = 'active'
	LEFT JOIN user_profiles p ON p.user_id = r.id
`

// A closed chat was dealt with; without an active staff member the messages wait unmarked.
const supportStaffChats = `c.status = 'open' AND EXISTS (SELECT 1 FROM users u
	WHERE u.id = c.user_id AND u.deleted_at IS NULL AND u.status NOT IN ('blocked', 'deleted'))
	AND EXISTS (SELECT 1 FROM users s
		WHERE s.role IN ('admin', 'subadmin') AND s.deleted_at IS NULL AND s.status = 'active')`

// Messages of a user who cannot be emailed stay unmarked, so reactivation still sends the email.
const supportActiveOwner = `EXISTS (SELECT 1 FROM users u
	WHERE u.id = c.user_id AND u.deleted_at IS NULL AND u.status = 'active')`

var (
	querySupportMessageUnread = fmt.Sprintf(supportUnreadTemplate, "=", supportStaffChats, "r.role IN ('admin', 'subadmin')")
	querySupportReplyUnread   = fmt.Sprintf(supportUnreadTemplate, "<>", supportActiveOwner, "r.id = d.user_id")
)

// SupportUnread tags the ScheduledWorker instantiation that queues emails about unread support messages.
type SupportUnread string

// NewSupportUnreadWorker returns a ScheduledWorker that queues the unread support emails on every interval.
func NewSupportUnreadWorker(queryRunner db.QueryRunner, jsonLogger *logger.Logger, interval time.Duration) *ScheduledWorker[SupportUnread] {
	return NewScheduledWorker[SupportUnread](jsonLogger, interval, nameSupportUnread, func(ctx context.Context) error {
		return queueSupportUnread(ctx, queryRunner)
	})
}

// queueSupportUnread handles both sides; a failure of one does not stop the other.
func queueSupportUnread(ctx context.Context, q db.QueryRunner) error {
	var failed error
	for _, side := range []struct {
		query string
		event events.EventType
	}{
		{querySupportMessageUnread, events.EventSupportMessageUnread},
		{querySupportReplyUnread, events.EventSupportReplyUnread},
	} {
		_, err := q.Exec(ctx, side.query, supportUnreadAfter.Seconds(), events.AggregationTypeSupportChat, side.event)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("worker.queueSupportUnread %s: %w", side.event, err))
		}
	}
	return failed
}
