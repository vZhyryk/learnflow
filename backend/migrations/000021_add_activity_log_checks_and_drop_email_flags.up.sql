-- activity_log is empty (nothing wrote to it before this change), so the CHECKs are added directly instead of NOT VALID + VALIDATE.
ALTER TABLE activity_log
    ADD CONSTRAINT activity_log_event_type_check CHECK (event_type IN ('create', 'cancel', 'complete', 'update')),
    ADD CONSTRAINT activity_log_resource_type_check CHECK (resource_type IN ('booking', 'payment', 'article', 'content', 'course'));

-- Email policy of 2026-12-21: booking, reminder, failed-job and course/content announcement emails are mandatory,
-- so only email_on_announcement, email_on_support_reply and email_on_support_message remain as opt-outs.
-- The dropped flags held no data worth keeping: nothing but the booking workers read them, and every row still has the default.
-- Deploy with the API and worker stopped (or this migration first): the previous build still selects the dropped columns.
ALTER TABLE notification_preferences
    DROP COLUMN email_on_booking_confirmed,
    DROP COLUMN email_on_booking_rescheduled,
    DROP COLUMN email_on_booking_cancelled,
    DROP COLUMN email_on_consultation_booked,
    DROP COLUMN email_on_reminder,
    DROP COLUMN email_on_failed_job,
    DROP COLUMN email_on_new_content;

-- The new kind list drops kinds nothing writes (booking_confirmed, admin_message, new_content, re_engagement, announcement_sent);
-- NOT VALID + VALIDATE run in this one transaction, so the lock is held until commit; acceptable because notifications is small (same pattern as 000020).
ALTER TABLE notifications
    DROP CONSTRAINT notifications_kind_check,
    ADD CONSTRAINT notifications_kind_check CHECK (kind IN ('booking_created', 'consultation_booked_admin', 'booking_rescheduled', 'booking_cancelled', 'reminder', 'failed_job_alert', 'support_message_admin', 'payment_confirmed', 'refund_processed')) NOT VALID;

ALTER TABLE notifications
    VALIDATE CONSTRAINT notifications_kind_check;
