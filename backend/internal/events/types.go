package events

import "slices"

// EventType identifies the kind of domain event being emitted.
type EventType string

// Domain event type constants.
const (
	EventUserRegistered                     EventType = "user.registered"
	EventUserBlocked                        EventType = "user.blocked"
	EventUserUnBlocked                      EventType = "user.unblocked"
	EventUserDeleted                        EventType = "user.deleted"
	EventUserRestored                       EventType = "user.restored"
	EventEmailChange                        EventType = "email.change"
	EventAccountRecovery                    EventType = "account.recovery"
	EventPasswordReset                      EventType = "password.reset"
	EventBookingAdminCreated                EventType = "booking.admin.created"
	EventBookingUserCreated                 EventType = "booking.user.created"
	EventBookingChangedRescheduled          EventType = "booking.changed.rescheduled"
	EventBookingAdminRescheduled            EventType = "booking.admin.rescheduled"
	EventBookingUserRescheduled             EventType = "booking.user.rescheduled"
	EventBookingAdminCancelled              EventType = "booking.admin.cancelled"
	EventBookingUserCancelled               EventType = "booking.user.cancelled"
	EventBookingAdminReminder               EventType = "booking.admin.reminder"
	EventBookingUserReminder                EventType = "booking.user.reminder"
	EventPaymentCompleted                   EventType = "payment.completed"
	EventAnnouncementApprove                EventType = "announcement.approved"
	EventRegistrationAttemptOnExistingEmail EventType = "user.existed.register"
	EventAnnouncementDeliver                EventType = "announcement.deliver"
	EventGrantAccess                        EventType = "user.grant.access"
	EventFailedJobDigest                    EventType = "failed_job.digest"
	EventFailedJobCritical                  EventType = "failed_job.critical"
	EventSupportMessageUnread               EventType = "support.message.unread"
	EventSupportReplyUnread                 EventType = "support.reply.unread"
)

// knownEventTypes lists every registered event type; each one names the Redis list its consumer reads.
var knownEventTypes = []EventType{
	EventUserRegistered,
	EventUserBlocked,
	EventUserUnBlocked,
	EventUserRestored,
	EventUserDeleted,
	EventEmailChange,
	EventAccountRecovery,
	EventPasswordReset,
	EventBookingChangedRescheduled,
	EventBookingAdminRescheduled,
	EventBookingUserRescheduled,
	EventBookingAdminCreated,
	EventBookingUserCreated,
	EventPaymentCompleted,
	EventAnnouncementApprove,
	EventRegistrationAttemptOnExistingEmail,
	EventAnnouncementDeliver,
	EventBookingAdminCancelled,
	EventBookingUserCancelled,
	EventBookingAdminReminder,
	EventBookingUserReminder,
	EventFailedJobDigest,
	EventFailedJobCritical,
	EventGrantAccess,
	EventSupportMessageUnread,
	EventSupportReplyUnread,
}

// KnownEventTypes returns a copy of the registered event types.
func KnownEventTypes() []EventType {
	return slices.Clone(knownEventTypes)
}

// IsKnownEventType reports whether t is a registered event type.
func IsKnownEventType(t EventType) bool {
	return slices.Contains(knownEventTypes, t)
}

// AggregationType identifies the domain aggregate that owns the event.
type AggregationType string

// Aggregate type constants.
const (
	AggregationTypeUser         AggregationType = "user"
	AggregationTypeEmail        AggregationType = "email"
	AggregationTypeAccount      AggregationType = "account"
	AggregationTypePassword     AggregationType = "password"
	AggregationTypeBrief        AggregationType = "brief"
	AggregationTypeBooking      AggregationType = "booking"
	AggregationTypePayment      AggregationType = "payment"
	AggregationTypeAnnouncement AggregationType = "announcement"
	AggregationTypeFailedJob    AggregationType = "failed_job"
	AggregationTypeSupportChat  AggregationType = "support_chat"
)
