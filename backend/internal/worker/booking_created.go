package worker

import (
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"

	"github.com/redis/go-redis/v9"
)

// NewBookingCreatedAdmin returns an EmailWorker that tells the consultant a client booked a consultation with them.
func NewBookingCreatedAdmin(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.BookingCreatedPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.BookingCreatedPayload]{
		EventType:        string(events.EventBookingAdminCreated),
		AggregationType:  string(events.AggregationTypeBooking),
		Name:             "email_booking_created_admin",
		NotificationKind: "consultation_booked_admin",
		RecipientID:      func(p events.BookingCreatedPayload) string { return p.RecipientID },
		PrefField:        func(p *notificationPreferences) bool { return p.EmailOnConsultationBooked },
		Schema:           "email_booking_created_admin.html",
		SchemaFields: []SchemaField[events.BookingCreatedPayload]{
			{Name: "name", Value: func(p events.BookingCreatedPayload, _ string) string { return p.ConsultantName }},
			{Name: "client_name", Value: func(p events.BookingCreatedPayload, _ string) string { return p.ClientName }},
			{Name: "start", Value: func(p events.BookingCreatedPayload, _ string) string { return p.Start }},
			{Name: "duration", Value: func(p events.BookingCreatedPayload, _ string) string { return p.Duration }},
			{Name: "goal_type", Value: func(p events.BookingCreatedPayload, _ string) string { return p.GoalType }},
			{Name: "goal", Value: func(p events.BookingCreatedPayload, _ string) string { return p.Goal }},
		},
	})
}

// NewBookingCreatedUser returns an EmailWorker that confirms a new booking to the client.
func NewBookingCreatedUser(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.BookingCreatedPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.BookingCreatedPayload]{
		EventType:        string(events.EventBookingUserCreated),
		AggregationType:  string(events.AggregationTypeBooking),
		Name:             "email_booking_created_user",
		NotificationKind: "booking_created",
		RecipientID:      func(p events.BookingCreatedPayload) string { return p.RecipientID },
		PrefField:        func(p *notificationPreferences) bool { return p.EmailOnBookingConfirmed },
		Schema:           "email_booking_created_user.html",
		SchemaFields: []SchemaField[events.BookingCreatedPayload]{
			{Name: "name", Value: func(p events.BookingCreatedPayload, _ string) string { return p.ClientName }},
			{Name: "consultant_name", Value: func(p events.BookingCreatedPayload, _ string) string { return p.ConsultantName }},
			{Name: "start", Value: func(p events.BookingCreatedPayload, _ string) string { return p.Start }},
			{Name: "duration", Value: func(p events.BookingCreatedPayload, _ string) string { return p.Duration }},
			{Name: "goal_type", Value: func(p events.BookingCreatedPayload, _ string) string { return p.GoalType }},
		},
	})
}
