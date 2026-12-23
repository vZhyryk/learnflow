package worker

import (
	"learnflow_backend/internal/events"
	"strconv"
)

// bookingEmail builds the Config of a booking email; the name doubles as the template file (name + ".html").
func bookingEmail[T requiredFielder](event events.EventType, name, kind string, recipientID func(p T) string, fields ...SchemaField[T]) Config[T] {
	return Config[T]{
		EventType:        string(event),
		AggregationType:  string(events.AggregationTypeBooking),
		Name:             name,
		NotificationKind: kind,
		RecipientID:      recipientID,
		Schema:           name + ".html",
		SchemaFields:     fields,
	}
}

// field is a template variable read straight from the payload.
func field[T requiredFielder](name string, get func(p T) string) SchemaField[T] {
	return SchemaField[T]{Name: name, Value: func(p T, _ string) string { return get(p) }}
}

// NewBookingCreatedAdmin returns an EmailWorker that tells the consultant a client booked a consultation with them.
func NewBookingCreatedAdmin(deps EmailDeps) *EmailWorker[events.BookingCreatedPayload] {
	return NewEmailWorker(deps, bookingEmail(events.EventBookingAdminCreated, "email_booking_created_admin", "consultation_booked_admin",
		func(p events.BookingCreatedPayload) string { return p.RecipientID },
		field("name", func(p events.BookingCreatedPayload) string { return p.ConsultantName }),
		field("client_name", func(p events.BookingCreatedPayload) string { return p.ClientName }),
		field("start", func(p events.BookingCreatedPayload) string { return p.Start }),
		field("duration", func(p events.BookingCreatedPayload) string { return p.Duration }),
		field("goal_type", func(p events.BookingCreatedPayload) string { return p.GoalType }),
		field("goal", func(p events.BookingCreatedPayload) string { return p.Goal })))
}

// NewBookingCreatedUser returns an EmailWorker that confirms a new booking to the client.
func NewBookingCreatedUser(deps EmailDeps) *EmailWorker[events.BookingCreatedPayload] {
	return NewEmailWorker(deps, bookingEmail(events.EventBookingUserCreated, "email_booking_created_user", "booking_created",
		func(p events.BookingCreatedPayload) string { return p.RecipientID },
		field("name", func(p events.BookingCreatedPayload) string { return p.ClientName }),
		field("consultant_name", func(p events.BookingCreatedPayload) string { return p.ConsultantName }),
		field("start", func(p events.BookingCreatedPayload) string { return p.Start }),
		field("duration", func(p events.BookingCreatedPayload) string { return p.Duration }),
		field("goal_type", func(p events.BookingCreatedPayload) string { return p.GoalType })))
}

// NewBookingCancelAdmin returns an EmailWorker that tells the consultant a client cancelled their booking.
func NewBookingCancelAdmin(deps EmailDeps) *EmailWorker[events.BookingCancelPayload] {
	return NewEmailWorker(deps, bookingEmail(events.EventBookingAdminCancelled, "email_booking_cancelled_admin", "booking_cancelled",
		func(p events.BookingCancelPayload) string { return p.RecipientID },
		field("name", func(p events.BookingCancelPayload) string { return p.ConsultantName }),
		field("client_name", func(p events.BookingCancelPayload) string { return p.ClientName }),
		field("start", func(p events.BookingCancelPayload) string { return p.Start }),
		field("duration", func(p events.BookingCancelPayload) string { return p.Duration })))
}

// NewBookingCancelUser returns an EmailWorker that tells the client the consultant cancelled their booking.
func NewBookingCancelUser(deps EmailDeps) *EmailWorker[events.BookingCancelPayload] {
	return NewEmailWorker(deps, bookingEmail(events.EventBookingUserCancelled, "email_booking_cancelled_user", "booking_cancelled",
		func(p events.BookingCancelPayload) string { return p.RecipientID },
		field("name", func(p events.BookingCancelPayload) string { return p.ClientName }),
		field("consultant_name", func(p events.BookingCancelPayload) string { return p.ConsultantName }),
		field("start", func(p events.BookingCancelPayload) string { return p.Start }),
		field("duration", func(p events.BookingCancelPayload) string { return p.Duration })))
}

// NewBookingConsultantChanged returns an EmailWorker that tells the previous consultant their slot was freed by a reschedule.
func NewBookingConsultantChanged(deps EmailDeps) *EmailWorker[events.BookingRescheduleChangedPayload] {
	return NewEmailWorker(deps, bookingEmail(events.EventBookingChangedRescheduled, "email_booking_consultant_changed", "booking_rescheduled",
		func(p events.BookingRescheduleChangedPayload) string { return p.RecipientID },
		field("name", func(p events.BookingRescheduleChangedPayload) string { return p.ConsultantName }),
		field("client_name", func(p events.BookingRescheduleChangedPayload) string { return p.ClientName }),
		field("old_start", func(p events.BookingRescheduleChangedPayload) string { return p.OldStart }),
		field("duration", func(p events.BookingRescheduleChangedPayload) string { return p.Duration })))
}

// NewBookingRescheduleAdmin returns an EmailWorker that tells the consultant a booking was rescheduled into their calendar.
func NewBookingRescheduleAdmin(deps EmailDeps) *EmailWorker[events.BookingRescheduleAdminPayload] {
	return NewEmailWorker(deps, bookingEmail(events.EventBookingAdminRescheduled, "email_booking_rescheduled_admin", "booking_rescheduled",
		func(p events.BookingRescheduleAdminPayload) string { return p.RecipientID },
		field("name", func(p events.BookingRescheduleAdminPayload) string { return p.ConsultantName }),
		field("client_name", func(p events.BookingRescheduleAdminPayload) string { return p.ClientName }),
		field("old_start", func(p events.BookingRescheduleAdminPayload) string { return p.OldStart }),
		field("new_start", func(p events.BookingRescheduleAdminPayload) string { return p.NewStart }),
		field("duration", func(p events.BookingRescheduleAdminPayload) string { return p.Duration })))
}

// NewBookingRescheduleUser returns an EmailWorker that tells the client their booking was rescheduled.
func NewBookingRescheduleUser(deps EmailDeps) *EmailWorker[events.BookingRescheduleUserPayload] {
	return NewEmailWorker(deps, bookingEmail(events.EventBookingUserRescheduled, "email_booking_rescheduled_user", "booking_rescheduled",
		func(p events.BookingRescheduleUserPayload) string { return p.RecipientID },
		field("name", func(p events.BookingRescheduleUserPayload) string { return p.ClientName }),
		field("consultant_name", func(p events.BookingRescheduleUserPayload) string { return p.ConsultantName }),
		field("old_start", func(p events.BookingRescheduleUserPayload) string { return p.OldStart }),
		field("new_start", func(p events.BookingRescheduleUserPayload) string { return p.NewStart }),
		field("duration", func(p events.BookingRescheduleUserPayload) string { return p.Duration })))
}

// NewBookingReminderUser returns an EmailWorker that reminds the client of an upcoming consultation.
func NewBookingReminderUser(deps EmailDeps) *EmailWorker[events.BookingReminderPayload] {
	return NewEmailWorker(deps, bookingEmail(events.EventBookingUserReminder, "email_booking_reminder_user", "reminder",
		func(p events.BookingReminderPayload) string { return p.RecipientID },
		field("name", func(p events.BookingReminderPayload) string { return p.ClientName }),
		field("consultant_name", func(p events.BookingReminderPayload) string { return p.ConsultantName }),
		field("start", func(p events.BookingReminderPayload) string { return p.Start }),
		field("duration", func(p events.BookingReminderPayload) string { return p.Duration }),
		field("hours", func(p events.BookingReminderPayload) string { return strconv.Itoa(p.HoursBefore) })))
}

// NewBookingReminderAdmin returns an EmailWorker that reminds the consultant of an upcoming consultation.
func NewBookingReminderAdmin(deps EmailDeps) *EmailWorker[events.BookingReminderPayload] {
	return NewEmailWorker(deps, bookingEmail(events.EventBookingAdminReminder, "email_booking_reminder_admin", "reminder",
		func(p events.BookingReminderPayload) string { return p.RecipientID },
		field("name", func(p events.BookingReminderPayload) string { return p.ConsultantName }),
		field("client_name", func(p events.BookingReminderPayload) string { return p.ClientName }),
		field("start", func(p events.BookingReminderPayload) string { return p.Start }),
		field("duration", func(p events.BookingReminderPayload) string { return p.Duration }),
		field("hours", func(p events.BookingReminderPayload) string { return strconv.Itoa(p.HoursBefore) })))
}
