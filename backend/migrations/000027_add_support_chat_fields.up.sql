-- support_chats is empty (nothing writes it yet), so the index is not CONCURRENTLY.
-- The replaced CHECKs are NOT VALID here and validated in 000028.
-- A chat is closed exactly when it has closed_at; the empty table needs no NOT VALID step.
ALTER TABLE support_chats
    ADD COLUMN closed_at timestamptz,
    ADD CONSTRAINT support_chats_closed_at_check CHECK ((status = 'closed') = (closed_at IS NOT NULL));

CREATE INDEX idx_support_chats_user_id
    ON support_chats(user_id);

-- The composite key keeps a quoted message inside its own chat.
ALTER TABLE support_messages
    ADD COLUMN reply_to_message_id uuid,
    ADD COLUMN email_queued_at     timestamptz,
    ADD CONSTRAINT support_messages_chat_id_id_unique UNIQUE (chat_id, id),
    ADD CONSTRAINT support_messages_reply_to_fkey FOREIGN KEY (chat_id, reply_to_message_id)
        REFERENCES support_messages (chat_id, id) ON DELETE RESTRICT;

ALTER TABLE notifications
    DROP CONSTRAINT notifications_kind_check,
    ADD CONSTRAINT notifications_kind_check CHECK (kind IN ('booking_created', 'consultation_booked_admin', 'booking_rescheduled', 'booking_cancelled', 'reminder', 'failed_job_alert', 'support_message_admin', 'payment_confirmed', 'refund_processed', 'support_reply')) NOT VALID;

ALTER TABLE admin_actions
    DROP CONSTRAINT admin_actions_action_type_check,
    ADD CONSTRAINT admin_actions_action_type_check CHECK (action_type IN ('confirm_booking', 'cancel_booking', 'complete_booking', 'grant_item_access', 'issue_refund', 'record_expense', 'block_user', 'unblock_user', 'reschedule_booking', 'close_support_chat', 'assign_subadmin', 'revoke_subadmin', 'delete_user', 'create_gift_coupon', 'revoke_gift_coupon', 'publish_item', 'delete_item', 'archive_item', 'create_item', 'update_item', 'approve_item', 'restore_user', 'add_notes', 'set_no_show', 'reopen_support_chat')) NOT VALID;
