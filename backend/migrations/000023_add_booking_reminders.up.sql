-- booking_reminders is a new feature table, so its indexes are created together with it (the new-table exception of
-- db-conventions.md). A row is one reminder for one recipient, planned when a booking is created or rescheduled.
CREATE TABLE booking_reminders (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    booking_id      uuid        NOT NULL REFERENCES consultation_bookings(id) ON DELETE RESTRICT,
    recipient_id    uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    recipient_role  text        NOT NULL CONSTRAINT booking_reminders_recipient_role_check CHECK (recipient_role IN ('client', 'consultant')),
    hours_before    integer     NOT NULL CONSTRAINT booking_reminders_hours_before_check CHECK (hours_before > 0),
    remind_at       timestamptz NOT NULL,
    send_until      timestamptz NOT NULL,
    status          text        NOT NULL DEFAULT 'pending' CONSTRAINT booking_reminders_status_check CHECK (status IN ('pending', 'sent', 'failed')),
    attempt_count   integer     NOT NULL DEFAULT 0 CONSTRAINT booking_reminders_attempt_count_check CHECK (attempt_count >= 0),
    last_error      text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT booking_reminders_unique_reminder UNIQUE (booking_id, recipient_role, hours_before, remind_at),
    CONSTRAINT booking_reminders_send_until_after_remind_at CHECK (send_until > remind_at)
);

CREATE INDEX idx_booking_reminders_remind_at_pending
    ON booking_reminders(remind_at) WHERE status = 'pending';
