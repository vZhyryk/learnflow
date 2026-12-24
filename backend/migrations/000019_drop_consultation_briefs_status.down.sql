-- The VALIDATE CONSTRAINT step of the up migration cannot be undone and is not reverted here.
-- Widening the CHECK is trivially satisfied by existing rows, so it is added without NOT VALID.
-- The old schema knows no 'no_show' and allows one brief per slot, so such rows are mapped before the constraints return.
DROP INDEX idx_consultation_bookings_slot_id_active_unique;
DROP INDEX idx_consultation_bookings_brief_id_unique;
DROP INDEX idx_consultation_bookings_handled_by_user_id;

UPDATE consultation_bookings SET status = 'completed' WHERE status = 'no_show';

ALTER TABLE consultation_bookings
    DROP CONSTRAINT consultation_bookings_status_check,
    ADD CONSTRAINT consultation_bookings_status_check CHECK (status IN ('created', 'confirmed', 'cancelled', 'rescheduled', 'completed')),
    ADD COLUMN rescheduled_from_booking_id uuid REFERENCES consultation_bookings(id),
    ALTER COLUMN status DROP DEFAULT,
    ADD COLUMN deleted_at timestamptz,
    ALTER COLUMN scheduled_at DROP NOT NULL;

CREATE UNIQUE INDEX idx_consultation_bookings_brief_id_unique
    ON consultation_bookings(brief_id) WHERE rescheduled_from_booking_id IS NULL;
CREATE INDEX idx_consultation_bookings_brief_id
    ON consultation_bookings(brief_id);

ALTER TABLE consultation_briefs
    ADD COLUMN status text NOT NULL DEFAULT 'submitted'
        CONSTRAINT consultation_briefs_status_check CHECK (status IN ('submitted', 'processing', 'booked', 'failed')),
    ADD COLUMN submitted_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN metadata_json jsonb,
    ALTER COLUMN goal DROP NOT NULL,
    ALTER COLUMN context DROP NOT NULL,
    ALTER COLUMN goal_type DROP NOT NULL,
    ADD COLUMN deleted_at timestamptz;

ALTER TABLE consultation_briefs
    ALTER COLUMN status DROP DEFAULT;

ALTER TABLE admin_actions
    DROP CONSTRAINT admin_actions_target_type_check,
    ADD CONSTRAINT admin_actions_target_type_check CHECK (target_type IN ('user', 'booking', 'course', 'failed_job', 'payment', 'support_chat', 'review', 'announcement', 'article', 'gift_coupon', 'content_item', 'expense', 'consultation_slot')) NOT VALID,
    DROP CONSTRAINT admin_actions_action_type_check,
    ADD CONSTRAINT admin_actions_action_type_check CHECK (action_type IN ('confirm_booking', 'cancel_booking', 'grant_item_access', 'issue_refund', 'record_expense', 'block_user', 'unblock_user', 'reschedule_booking', 'close_support_chat', 'assign_subadmin', 'revoke_subadmin', 'delete_user', 'create_gift_coupon', 'revoke_gift_coupon', 'publish_item', 'delete_item', 'archive_item', 'create_item', 'update_item', 'approve_item', 'restore_user')) NOT VALID;

CREATE INDEX idx_consultation_briefs_status
    ON consultation_briefs(status) WHERE deleted_at IS NULL;
-- A slot booked again after a cancellation has several briefs: only the newest stays active.
UPDATE consultation_briefs AS b SET status = 'failed'
WHERE EXISTS (SELECT 1 FROM consultation_briefs n WHERE n.slot_id = b.slot_id AND (n.created_at, n.id) > (b.created_at, b.id));

CREATE UNIQUE INDEX idx_consultation_briefs_slot_id_active_unique
    ON consultation_briefs(slot_id) WHERE deleted_at IS NULL AND status <> 'failed';

ALTER TABLE consultation_slots
    RENAME CONSTRAINT consultation_slots_duration_minutes_check TO consultation_slots_duration_positive;
