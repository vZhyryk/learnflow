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
		Schema:           "email_booking_cancelled_user.html",
		SchemaFields: []SchemaField[events.BookingCancelPayload]{
			{Name: "name", Value: func(p events.BookingCancelPayload, _ string) string { return p.ClientName }},
			{Name: "consultant_name", Value: func(p events.BookingCancelPayload, _ string) string { return p.ConsultantName }},
			{Name: "start", Value: func(p events.BookingCancelPayload, _ string) string { return p.Start }},
			{Name: "duration", Value: func(p events.BookingCancelPayload, _ string) string { return p.Duration }},
		},
	})
}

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
