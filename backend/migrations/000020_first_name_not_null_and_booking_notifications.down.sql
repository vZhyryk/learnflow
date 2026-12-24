-- Rows with the new kinds would break the old list, so the restored CHECK stays NOT VALID.
ALTER TABLE notifications
    DROP CONSTRAINT notifications_kind_check,
    ADD CONSTRAINT notifications_kind_check CHECK (kind IN ('booking_created', 'booking_confirmed', 'payment_confirmed', 'refund_processed', 'reminder', 'admin_message', 'new_content', 'consultation_booked_admin', 'support_message_admin', 're_engagement', 'failed_job_alert', 'announcement_sent')) NOT VALID;

ALTER TABLE notification_preferences
    DROP COLUMN email_on_booking_cancelled,
    DROP COLUMN email_on_booking_rescheduled;

-- The 'User' backfill is not reverted: it cannot be told apart from a real first name.
ALTER TABLE user_profiles
    ALTER COLUMN first_name DROP NOT NULL;
