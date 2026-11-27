package worker

import (
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"

	"github.com/redis/go-redis/v9"
)

// NewBookingConsultantChanged returns an EmailWorker that tells the previous consultant their slot was freed by a reschedule.
func NewBookingConsultantChanged(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.BookingRescheduleChangedPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.BookingRescheduleChangedPayload]{
		EventType:        string(events.EventBookingChangedRescheduled),
		AggregationType:  string(events.AggregationTypeBooking),
		Name:             "email_booking_consultant_changed",
		NotificationKind: "booking_rescheduled",
		RecipientID:      func(p events.BookingRescheduleChangedPayload) string { return p.RecipientID },
		PrefField:        func(p *notificationPreferences) bool { return p.EmailOnBookingRescheduled },
		Schema:           "email_booking_consultant_changed.html",
		SchemaFields: []SchemaField[events.BookingRescheduleChangedPayload]{
			{Name: "name", Value: func(p events.BookingRescheduleChangedPayload, _ string) string { return p.ConsultantName }},
			{Name: "client_name", Value: func(p events.BookingRescheduleChangedPayload, _ string) string { return p.ClientName }},
			{Name: "old_start", Value: func(p events.BookingRescheduleChangedPayload, _ string) string { return p.OldStart }},
			{Name: "duration", Value: func(p events.BookingRescheduleChangedPayload, _ string) string { return p.Duration }},
		},
	})
}

// NewBookingRescheduleAdmin returns an EmailWorker that tells the consultant a booking was rescheduled into their calendar.
func NewBookingRescheduleAdmin(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.BookingRescheduleAdminPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.BookingRescheduleAdminPayload]{
		EventType:        string(events.EventBookingAdminRescheduled),
		AggregationType:  string(events.AggregationTypeBooking),
		Name:             "email_booking_rescheduled_admin",
		NotificationKind: "booking_rescheduled",
		RecipientID:      func(p events.BookingRescheduleAdminPayload) string { return p.RecipientID },
		PrefField:        func(p *notificationPreferences) bool { return p.EmailOnBookingRescheduled },
		Schema:           "email_booking_rescheduled_admin.html",
		SchemaFields: []SchemaField[events.BookingRescheduleAdminPayload]{
			{Name: "name", Value: func(p events.BookingRescheduleAdminPayload, _ string) string { return p.ConsultantName }},
			{Name: "client_name", Value: func(p events.BookingRescheduleAdminPayload, _ string) string { return p.ClientName }},
			{Name: "old_start", Value: func(p events.BookingRescheduleAdminPayload, _ string) string { return p.OldStart }},
			{Name: "new_start", Value: func(p events.BookingRescheduleAdminPayload, _ string) string { return p.NewStart }},
			{Name: "duration", Value: func(p events.BookingRescheduleAdminPayload, _ string) string { return p.Duration }},
		},
	})
}

// NewBookingRescheduleUser returns an EmailWorker that tells the client their booking was rescheduled.
func NewBookingRescheduleUser(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.BookingRescheduleUserPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.BookingRescheduleUserPayload]{
		EventType:        string(events.EventBookingUserRescheduled),
		AggregationType:  string(events.AggregationTypeBooking),
		Name:             "email_booking_rescheduled_user",
		NotificationKind: "booking_rescheduled",
		RecipientID:      func(p events.BookingRescheduleUserPayload) string { return p.RecipientID },
		PrefField:        func(p *notificationPreferences) bool { return p.EmailOnBookingRescheduled },
		Schema:           "email_booking_rescheduled_user.html",
		SchemaFields: []SchemaField[events.BookingRescheduleUserPayload]{
			{Name: "name", Value: func(p events.BookingRescheduleUserPayload, _ string) string { return p.ClientName }},
			{Name: "consultant_name", Value: func(p events.BookingRescheduleUserPayload, _ string) string { return p.ConsultantName }},
			{Name: "old_start", Value: func(p events.BookingRescheduleUserPayload, _ string) string { return p.OldStart }},
			{Name: "new_start", Value: func(p events.BookingRescheduleUserPayload, _ string) string { return p.NewStart }},
			{Name: "duration", Value: func(p events.BookingRescheduleUserPayload, _ string) string { return p.Duration }},
		},
	})
}
