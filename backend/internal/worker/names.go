package worker

// Label values of the workers in the worker_* and job_* metrics: the "worker" label of pollers, email workers and the
// announcement fan-out, the "task" label of scheduled and cleanup tasks. One style (snake_case); the alert rules in
// infrastructure/prometheus/rules match the task names, so rename them together.
const (
	nameOutboxPoller               = "outbox_poller"
	nameAnnouncementDeliveryPoller = "announcement_delivery_poller"
	nameBookingReminderPoller      = "booking_reminder_poller"
	nameDLQRetryPoller             = "dlq_retry_poller"
	nameAnnouncementFanOut         = "announcement_fanout"

	nameOutboxCleanup          = "outbox_cleanup"
	nameAnnouncementCleanup    = "announcement_cleanup"
	nameBookingReminderCleanup = "booking_reminder_cleanup"
	nameSessionCleanup         = "session_cleanup"
	nameNotificationCleanup    = "notification_cleanup"
	nameFailedJobCleanup       = "failed_job_cleanup"
	nameExpireBookings         = "expire_bookings"
	nameSupportUnread          = "support_unread"
	nameTokenCleanupPrefix     = "token_cleanup:"
	nameGenerateSlots          = "generate_slots"
	nameFailedJobDigest        = "failed_job_digest"
	nameFailedJobBurst         = "failed_job_burst"
)
