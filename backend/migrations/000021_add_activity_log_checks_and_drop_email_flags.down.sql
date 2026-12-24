-- The restored kind list is a superset of the current one, so every row passes.
ALTER TABLE notifications
    DROP CONSTRAINT notifications_kind_check,
    ADD CONSTRAINT notifications_kind_check CHECK (kind IN ('booking_created', 'booking_confirmed', 'payment_confirmed', 'refund_processed', 'reminder', 'admin_message', 'new_content', 'consultation_booked_admin', 'support_message_admin', 're_engagement', 'failed_job_alert', 'announcement_sent', 'booking_rescheduled', 'booking_cancelled')) NOT VALID;

ALTER TABLE notifications
    VALIDATE CONSTRAINT notifications_kind_check;

-- Users' choices for the dropped flags are not recoverable; every row gets the column default (opted in).
ALTER TABLE notification_preferences
    ADD COLUMN email_on_booking_confirmed   boolean NOT NULL DEFAULT true,
    ADD COLUMN email_on_booking_rescheduled boolean NOT NULL DEFAULT true,
    ADD COLUMN email_on_booking_cancelled   boolean NOT NULL DEFAULT true,
    ADD COLUMN email_on_consultation_booked boolean NOT NULL DEFAULT true,
    ADD COLUMN email_on_reminder            boolean NOT NULL DEFAULT true,
    ADD COLUMN email_on_failed_job          boolean NOT NULL DEFAULT true,
    ADD COLUMN email_on_new_content         boolean NOT NULL DEFAULT true;

ALTER TABLE activity_log
    DROP CONSTRAINT IF EXISTS activity_log_event_type_check,
    DROP CONSTRAINT IF EXISTS activity_log_resource_type_check;
