-- user_profiles is small; SET NOT NULL scans it under a short ACCESS EXCLUSIVE lock instead of a NOT VALID CHECK step.
-- Rows without a first name get 'User', the greeting the code used as a fallback before the column became required.
UPDATE user_profiles
    SET first_name = 'User'
    WHERE first_name IS NULL OR first_name = '';

ALTER TABLE user_profiles
    ALTER COLUMN first_name SET NOT NULL;

-- Booking reschedule and cancel emails get their own opt-out flags; DEFAULT true keeps every existing user opted in.
ALTER TABLE notification_preferences
    ADD COLUMN email_on_booking_rescheduled boolean NOT NULL DEFAULT true,
    ADD COLUMN email_on_booking_cancelled   boolean NOT NULL DEFAULT true;

-- The new kind list is a superset of the old one, so existing rows always pass;
-- NOT VALID + VALIDATE keeps the ACCESS EXCLUSIVE lock short (same pattern as 000019).
ALTER TABLE notifications
    DROP CONSTRAINT notifications_kind_check,
    ADD CONSTRAINT notifications_kind_check CHECK (kind IN ('booking_created', 'booking_confirmed', 'payment_confirmed', 'refund_processed', 'reminder', 'admin_message', 'new_content', 'consultation_booked_admin', 'support_message_admin', 're_engagement', 'failed_job_alert', 'announcement_sent', 'booking_rescheduled', 'booking_cancelled')) NOT VALID;

ALTER TABLE notifications
    VALIDATE CONSTRAINT notifications_kind_check;
