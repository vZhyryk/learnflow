package consultationsrepository

import (
	"context"
	"fmt"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"time"
)

// ReplaceReminders drops the booking's pending reminders and plans the given ones for the client and the consultant;
// a reminder that already exists (for example an already sent one) is kept.
func (rep *Repository) ReplaceReminders(ctx context.Context, bookingID, clientID, consultantID string, plans []consultationsdomain.ReminderPlan) error {
	if err := rep.CancelReminders(ctx, bookingID); err != nil {
		return fmt.Errorf("repository.ReplaceReminders: %w", err)
	}

	if len(plans) == 0 {
		return nil
	}

	hours := make([]int, len(plans))
	remindAt := make([]time.Time, len(plans))
	sendUntil := make([]time.Time, len(plans))
	for i, plan := range plans {
		hours[i], remindAt[i], sendUntil[i] = plan.HoursBefore, plan.RemindAt, plan.SendUntil
	}

	recipients := []string{clientID, consultantID}
	roles := []string{consultationsdomain.ReminderRoleClient, consultationsdomain.ReminderRoleConsultant}
	if _, err := rep.QueryRunner(ctx).Exec(ctx, insertRemindersSQL, bookingID, recipients, roles, hours, remindAt, sendUntil); err != nil {
		return fmt.Errorf("repository.ReplaceReminders: %w", err)
	}

	return nil
}

// CancelReminders drops the booking's pending reminders.
func (rep *Repository) CancelReminders(ctx context.Context, bookingID string) error {
	if _, err := rep.QueryRunner(ctx).Exec(ctx, deletePendingRemindersSQL, bookingID); err != nil {
		return fmt.Errorf("repository.CancelReminders: %w", err)
	}

	return nil
}
