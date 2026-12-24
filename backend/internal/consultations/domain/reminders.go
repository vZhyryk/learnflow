package consultationsdomain

import "time"

// Recipient roles of a booking reminder; they match booking_reminders_recipient_role_check.
const (
	ReminderRoleClient     = "client"
	ReminderRoleConsultant = "consultant"
)

// Reminder timing. A reminder is sent from start-HoursBefore on and dropped after its cutoff, so a worker that was down
// still sends a late reminder but not one that no longer makes sense.
const (
	reminderDayBefore       = 24 * time.Hour
	reminderDayBeforeCutoff = 12 * time.Hour
	reminderHoursBefore     = 3 * time.Hour
	reminderHoursCutoff     = time.Hour

	reminderBothMinLead  = 48 * time.Hour
	reminderShortMinLead = 12 * time.Hour
)

// ReminderPlan is one reminder to send to each recipient of a booking.
type ReminderPlan struct {
	HoursBefore int
	RemindAt    time.Time
	SendUntil   time.Time
}

// PlanReminders decides which reminders a booking that starts at startsAt gets, judged from the moment it is made or
// moved: more than 48 hours ahead both (24 h and 3 h before), more than 12 hours ahead only the 3 h one, otherwise none.
func PlanReminders(now, startsAt time.Time) []ReminderPlan {
	lead := startsAt.Sub(now)

	var plans []ReminderPlan
	if lead > reminderBothMinLead {
		plans = append(plans, ReminderPlan{HoursBefore: 24, RemindAt: startsAt.Add(-reminderDayBefore), SendUntil: startsAt.Add(-reminderDayBeforeCutoff)})
	}

	if lead > reminderShortMinLead {
		plans = append(plans, ReminderPlan{HoursBefore: 3, RemindAt: startsAt.Add(-reminderHoursBefore), SendUntil: startsAt.Add(-reminderHoursCutoff)})
	}

	return plans
}
