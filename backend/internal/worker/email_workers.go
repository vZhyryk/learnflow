package worker

import (
	"learnflow_backend/internal/events"
	"strconv"
)

// NewEmailWorkers returns every email-sending worker, so cmd/worker registers them in one place.
func NewEmailWorkers(deps EmailDeps) []Worker {
	return []Worker{
		NewEmailVerificationWorker(deps),
		NewEmailChangeWorker(deps),
		NewPasswordResetWorker(deps),
		NewRegistrationAttemptsWorker(deps),
		NewAccountRecoveryWorker(deps),
		NewAnnouncementDeliveryWorker(deps),
		NewEmailUserBlockWorker(deps),
		NewEmailUserUnBlockWorker(deps),
		NewEmailUserDeleteWorker(deps),
		NewEmailUserRestoreWorker(deps),
		NewEmailGrantAccessWorker(deps),

		NewBookingConsultantChanged(deps),
		NewBookingRescheduleAdmin(deps),
		NewBookingRescheduleUser(deps),

		NewBookingCancelAdmin(deps),
		NewBookingCancelUser(deps),
		NewBookingCreatedAdmin(deps),
		NewBookingCreatedUser(deps),

		NewBookingReminderAdmin(deps),
		NewBookingReminderUser(deps),

		NewFailedJobDigestEmail(deps),
		NewFailedJobCriticalEmail(deps),

		NewSupportMessageUnreadEmail(deps),
		NewSupportReplyUnreadEmail(deps),
	}
}

func supportEmail(deps EmailDeps, event events.EventType, name, kind, chatPath string, pref func(*notificationPreferences) bool) *EmailWorker[events.SupportUnreadPayload] {
	return NewEmailWorker(deps, Config[events.SupportUnreadPayload]{
		EventType:        string(event),
		AggregationType:  string(events.AggregationTypeSupportChat),
		Name:             name,
		NotificationKind: kind,
		RecipientID:      func(p events.SupportUnreadPayload) string { return p.RecipientID },
		PrefField:        pref,
		Schema:           name + ".html",
		SchemaFields: []SchemaField[events.SupportUnreadPayload]{
			field("name", func(p events.SupportUnreadPayload) string { return p.Name }),
			field("count", func(p events.SupportUnreadPayload) string { return strconv.Itoa(p.Count) }),
			{Name: "chatUrl", Value: func(p events.SupportUnreadPayload, baseURL string) string { return baseURL + chatPath + p.ChatID }},
		},
	})
}

// NewSupportMessageUnreadEmail returns an EmailWorker that tells a staff member a user's message is still unread.
func NewSupportMessageUnreadEmail(deps EmailDeps) *EmailWorker[events.SupportUnreadPayload] {
	return supportEmail(deps, events.EventSupportMessageUnread, "email_support_message_unread", "support_message_admin", "/admin/support/chats/",
		func(p *notificationPreferences) bool { return p.EmailOnSupportMessage })
}

// NewSupportReplyUnreadEmail returns an EmailWorker that tells a user the support reply is still unread.
func NewSupportReplyUnreadEmail(deps EmailDeps) *EmailWorker[events.SupportUnreadPayload] {
	return supportEmail(deps, events.EventSupportReplyUnread, "email_support_reply_unread", "support_reply", "/support/chats/",
		func(p *notificationPreferences) bool { return p.EmailOnSupportReply })
}
