package worker

import (
	"learnflow_backend/internal/events"
	"strconv"
)

// NewBookingCreatedAdmin returns an EmailWorker that tells the consultant a client booked a consultation with them.
func NewBookingCreatedAdmin(deps EmailDeps) *EmailWorker[events.BookingCreatedPayload] {
	return NewEmailWorker(deps, Config[events.BookingCreatedPayload]{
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
func NewBookingCreatedUser(deps EmailDeps) *EmailWorker[events.BookingCreatedPayload] {
	return NewEmailWorker(deps, Config[events.BookingCreatedPayload]{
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
func NewBookingCancelAdmin(deps EmailDeps) *EmailWorker[events.BookingCancelPayload] {
	return NewEmailWorker(deps, Config[events.BookingCancelPayload]{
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
func NewBookingCancelUser(deps EmailDeps) *EmailWorker[events.BookingCancelPayload] {
	return NewEmailWorker(deps, Config[events.BookingCancelPayload]{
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
func NewBookingConsultantChanged(deps EmailDeps) *EmailWorker[events.BookingRescheduleChangedPayload] {
	return NewEmailWorker(deps, Config[events.BookingRescheduleChangedPayload]{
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
func NewBookingRescheduleAdmin(deps EmailDeps) *EmailWorker[events.BookingRescheduleAdminPayload] {
	return NewEmailWorker(deps, Config[events.BookingRescheduleAdminPayload]{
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
func NewBookingRescheduleUser(deps EmailDeps) *EmailWorker[events.BookingRescheduleUserPayload] {
	return NewEmailWorker(deps, Config[events.BookingRescheduleUserPayload]{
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

// NewBookingReminderUser returns an EmailWorker that reminds the client of an upcoming consultation.
func NewBookingReminderUser(deps EmailDeps) *EmailWorker[events.BookingReminderPayload] {
	return NewEmailWorker(deps, Config[events.BookingReminderPayload]{
		EventType:        string(events.EventBookingUserReminder),
		AggregationType:  string(events.AggregationTypeBooking),
		Name:             "email_booking_reminder_user",
		NotificationKind: "reminder",
		RecipientID:      func(p events.BookingReminderPayload) string { return p.RecipientID },
		Schema:           "email_booking_reminder_user.html",
		SchemaFields: []SchemaField[events.BookingReminderPayload]{
			{Name: "name", Value: func(p events.BookingReminderPayload, _ string) string { return p.ClientName }},
			{Name: "consultant_name", Value: func(p events.BookingReminderPayload, _ string) string { return p.ConsultantName }},
			{Name: "start", Value: func(p events.BookingReminderPayload, _ string) string { return p.Start }},
			{Name: "duration", Value: func(p events.BookingReminderPayload, _ string) string { return p.Duration }},
			{Name: "hours", Value: func(p events.BookingReminderPayload, _ string) string { return strconv.Itoa(p.HoursBefore) }},
		},
	})
}

// NewBookingReminderAdmin returns an EmailWorker that reminds the consultant of an upcoming consultation.
func NewBookingReminderAdmin(deps EmailDeps) *EmailWorker[events.BookingReminderPayload] {
	return NewEmailWorker(deps, Config[events.BookingReminderPayload]{
		EventType:        string(events.EventBookingAdminReminder),
		AggregationType:  string(events.AggregationTypeBooking),
		Name:             "email_booking_reminder_admin",
		NotificationKind: "reminder",
		RecipientID:      func(p events.BookingReminderPayload) string { return p.RecipientID },
		Schema:           "email_booking_reminder_admin.html",
		SchemaFields: []SchemaField[events.BookingReminderPayload]{
			{Name: "name", Value: func(p events.BookingReminderPayload, _ string) string { return p.ConsultantName }},
			{Name: "client_name", Value: func(p events.BookingReminderPayload, _ string) string { return p.ClientName }},
			{Name: "start", Value: func(p events.BookingReminderPayload, _ string) string { return p.Start }},
			{Name: "duration", Value: func(p events.BookingReminderPayload, _ string) string { return p.Duration }},
			{Name: "hours", Value: func(p events.BookingReminderPayload, _ string) string { return strconv.Itoa(p.HoursBefore) }},
		},
	})
}
