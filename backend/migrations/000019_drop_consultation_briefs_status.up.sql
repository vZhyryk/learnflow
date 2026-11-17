-- consultation_briefs and consultation_bookings are new, not-yet-released tables that are assumed to be empty
-- or tiny at deploy time, so the new CHECK and the unique indexes are created here instead of NOT VALID / CONCURRENTLY steps.
-- Brief status is dropped: the consultation state lives on the booking. Dropping the column also drops
-- idx_consultation_briefs_status and the status-based idx_consultation_briefs_slot_id_active_unique. The latter is not
-- re-created: a brief is always stored together with its booking, so the double-booking guard is the unique
-- index on consultation_bookings(slot_id), and a brief index would block booking a slot again after a cancellation.
ALTER TABLE consultation_briefs
    DROP COLUMN status,
    DROP COLUMN submitted_at,
    DROP COLUMN metadata_json,
    ALTER COLUMN goal SET NOT NULL,
    ALTER COLUMN context SET NOT NULL,
    ALTER COLUMN goal_type SET NOT NULL,
    DROP COLUMN deleted_at;

-- A reschedule moves the same booking to another slot, so rescheduled_from_booking_id and the
-- 'rescheduled' status are gone. Dropping the column also drops the partial idx_consultation_bookings_brief_id_unique.
ALTER TABLE consultation_bookings
    DROP CONSTRAINT consultation_bookings_status_check,
    ADD CONSTRAINT consultation_bookings_status_check CHECK (status IN ('created', 'confirmed', 'cancelled', 'completed', 'no_show')),
    DROP COLUMN rescheduled_from_booking_id,
    ALTER COLUMN status SET DEFAULT 'created',
    DROP COLUMN deleted_at,
    ALTER COLUMN scheduled_at SET NOT NULL;

DROP INDEX idx_consultation_bookings_brief_id;

-- One booking per brief; the plain brief_id index above is covered by this one.
CREATE UNIQUE INDEX idx_consultation_bookings_brief_id_unique
    ON consultation_bookings(brief_id);

-- A slot holds at most one live booking; this is the DB-level guard against double booking after a reschedule.
CREATE UNIQUE INDEX idx_consultation_bookings_slot_id_active_unique
    ON consultation_bookings(slot_id) WHERE status IN ('created', 'confirmed');

ALTER TABLE admin_actions
    DROP CONSTRAINT admin_actions_target_type_check,
    ADD CONSTRAINT admin_actions_target_type_check CHECK (target_type IN ('user', 'booking', 'brief', 'course', 'failed_job', 'payment', 'support_chat', 'review', 'announcement', 'article', 'gift_coupon', 'content_item', 'expense', 'consultation_slot')) NOT VALID,
    DROP CONSTRAINT admin_actions_action_type_check,
    ADD CONSTRAINT admin_actions_action_type_check CHECK (action_type IN ('confirm_booking', 'cancel_booking', 'complete_booking', 'grant_item_access', 'issue_refund', 'record_expense', 'block_user', 'unblock_user', 'reschedule_booking', 'close_support_chat', 'assign_subadmin', 'revoke_subadmin', 'delete_user', 'create_gift_coupon', 'revoke_gift_coupon', 'publish_item', 'delete_item', 'archive_item', 'create_item', 'update_item', 'approve_item', 'restore_user', 'add_notes', 'set_no_show')) NOT VALID;

-- Validates the NOT VALID constraints added above.
ALTER TABLE admin_actions
    VALIDATE CONSTRAINT admin_actions_target_type_check,
    VALIDATE CONSTRAINT admin_actions_action_type_check;

ALTER TABLE consultation_slots
    RENAME CONSTRAINT consultation_slots_duration_positive TO consultation_slots_duration_minutes_check;

CREATE INDEX idx_consultation_bookings_handled_by_user_id
    ON consultation_bookings(handled_by_user_id);
