package worker

import (
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"

	"github.com/redis/go-redis/v9"
)

// NewBookingCancelAdmin returns an EmailWorker that tells the consultant a client cancelled their booking.
func NewBookingCancelAdmin(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.BookingCancelPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.BookingCancelPayload]{
		EventType:        string(events.EventBookingAdminCancelled),
		AggregationType:  string(events.AggregationTypeBooking),
		Name:             "email_booking_cancelled_admin",
		NotificationKind: "booking_cancelled",
		RecipientID:      func(p events.BookingCancelPayload) string { return p.RecipientID },
		PrefField:        func(p *notificationPreferences) bool { return p.EmailOnBookingCancelled },
		Schema:           "email_booking_cancelled_admin.html",
		SchemaFields: []SchemaField[events.BookingCancelPayload]{
			{Name: "name", Value: func(p events.BookingCancelPayload, _ string) string { return p.ConsultantName }},
			{Name: "client_name", Value: func(p events.BookingCancelPayload, _ string) string { return p.ClientName }},
			{Name: "start", Value: func(p events.BookingCancelPayload, _ string) string { return p.Start }},
			{Name: "duration", Value: func(p events.BookingCancelPayload, _ string) string { return p.Duration }},
		},
	})
}

// NewBookingCancelUser returns an EmailWorker that tells the client the consultant cancelled their booking.
func NewBookingCancelUser(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.BookingCancelPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.BookingCancelPayload]{
		EventType:        string(events.EventBookingUserCancelled),
		AggregationType:  string(events.AggregationTypeBooking),
		Name:             "email_booking_cancelled_user",
		NotificationKind: "booking_cancelled",
		RecipientID:      func(p events.BookingCancelPayload) string { return p.RecipientID },
		PrefField:        func(p *notificationPreferences) bool { return p.EmailOnBookingCancelled },
		Schema:           "email_booking_cancelled_user.html",
		SchemaFields: []SchemaField[events.BookingCancelPayload]{
			{Name: "name", Value: func(p events.BookingCancelPayload, _ string) string { return p.ClientName }},
			{Name: "consultant_name", Value: func(p events.BookingCancelPayload, _ string) string { return p.ConsultantName }},
			{Name: "start", Value: func(p events.BookingCancelPayload, _ string) string { return p.Start }},
			{Name: "duration", Value: func(p events.BookingCancelPayload, _ string) string { return p.Duration }},
		},
	})
}
