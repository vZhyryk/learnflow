package worker

import (
	"encoding/json"
	"fmt"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"
	loctime "learnflow_backend/internal/infrastructure/time"
	"learnflow_backend/internal/shared/repository"
	"time"
)

// BookingReminderPoller parameterizes Poller[T] for booking_reminders: it publishes a self-contained
// events.BookingReminderPayload for the due reminders of confirmed bookings.
type BookingReminderPoller struct{}

const (
	bookingReminderPollInterval = time.Minute
	bookingReminderMaxAttempts  = 3

	// A reminder is due from remind_at until send_until, only while its booking is confirmed and the recipient is active.
	// The other party's name is the full name; the recipient's own is the first name.
	querySelectBookingReminders = `
		SELECT
			r.id,
			r.recipient_id,
			r.recipient_role,
			r.hours_before,
			r.booking_id,
			b.scheduled_at,
			s.duration_minutes,
			ru.email,
			COALESCE(rup.first_name, ''),
			concat_ws(' ', oup.first_name, oup.last_name)
		FROM booking_reminders r
		JOIN consultation_bookings b ON b.id = r.booking_id AND b.status = 'confirmed'
		JOIN consultation_slots s ON s.id = b.slot_id
		JOIN users ru ON ru.id = r.recipient_id AND ru.deleted_at IS NULL AND ru.status = 'active'
		LEFT JOIN user_profiles rup ON rup.user_id = r.recipient_id
		LEFT JOIN user_profiles oup ON oup.user_id = CASE r.recipient_role WHEN 'client' THEN s.consultant_id ELSE b.user_id END
		WHERE r.status = 'pending' AND r.remind_at <= now() AND r.send_until > now()
		ORDER BY r.remind_at
		LIMIT 100
		FOR UPDATE OF r SKIP LOCKED
	`

	// Marking a reminder sent also leaves its in-app notification, in the same statement.
	queryMarkBookingReminderSent = `
		WITH sent AS (
			UPDATE booking_reminders
			SET status = 'sent',
			updated_at = now()
			WHERE id = ANY($1::uuid[])
			RETURNING recipient_id, booking_id, hours_before
		)
		INSERT INTO notifications (user_id, kind, channel, title, body, delivery_status, payload_json, sent_at)
		SELECT recipient_id, 'reminder', 'in_app', 'Consultation reminder',
			'Your consultation starts in less than ' || hours_before || ' hours.', 'sent',
			jsonb_build_object('booking_id', booking_id), now()
		FROM sent
	`

	queryMarkBookingReminderFailed = `
		UPDATE booking_reminders
		SET status = CASE WHEN attempt_count + 1 >= $3 THEN 'failed' ELSE 'pending' END,
		attempt_count = attempt_count + 1,
		updated_at = now(),
		last_error = $2
		WHERE id = $1
	`
)

// bookingReminderScanner turns a due reminder row into the payload for the recipient's email; loc formats the start time.
func bookingReminderScanner(loc *time.Location) func(row repository.RowScanner) (PollerEntry[BookingReminderPoller], error) {
	return func(row repository.RowScanner) (PollerEntry[BookingReminderPoller], error) {
		var (
			entry                    PollerEntry[BookingReminderPoller]
			payload                  events.BookingReminderPayload
			role, otherName, ownName string
			scheduledAt              time.Time
			durationMinutes          int
		)

		err := row.Scan(&entry.ID, &payload.RecipientID, &role, &payload.HoursBefore, &payload.BookingID, &scheduledAt, &durationMinutes, &payload.Email, &ownName, &otherName)
		if err != nil {
			return entry, err
		}

		if payload.Duration, err = loctime.FormatDurationMinutes(durationMinutes); err != nil {
			return entry, fmt.Errorf("worker.bookingReminderScanner: %w", err)
		}
		payload.Start = loctime.FormatForEmail(scheduledAt, loc)

		if role == consultationsdomain.ReminderRoleClient {
			entry.EventType = events.EventBookingUserReminder
			payload.ClientName, payload.ConsultantName = ownName, otherName
		} else {
			entry.EventType = events.EventBookingAdminReminder
			payload.ConsultantName, payload.ClientName = ownName, otherName
		}

		data, err := json.Marshal(payload)
		if err != nil {
			return entry, fmt.Errorf("worker.bookingReminderScanner: marshal: %w", err)
		}
		entry.PayloadJSON = string(data)

		return entry, nil
	}
}

// NewBookingReminderPoller returns a Poller that publishes the due booking_reminders to Redis until ctx is cancelled.
func NewBookingReminderPoller(queryRunner db.QueryRunner, publisher events.Publisher, jsonLogger *logger.Logger, transactor Transactor, loc *time.Location) *Poller[BookingReminderPoller] {
	return NewPoller[BookingReminderPoller](queryRunner, publisher, jsonLogger, transactor, nameBookingReminderPoller, bookingReminderPollInterval, bookingReminderMaxAttempts, SQLList[BookingReminderPoller]{
		selectSQL:      querySelectBookingReminders,
		markSuccessSQL: queryMarkBookingReminderSent,
		markFailedSQL:  queryMarkBookingReminderFailed,
		scanEntry:      bookingReminderScanner(loc),
	})
}
