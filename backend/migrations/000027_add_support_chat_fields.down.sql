-- Fails if rows already use 'support_reply' or 'reopen_support_chat': remove or remap them first.
ALTER TABLE notifications
    DROP CONSTRAINT notifications_kind_check,
    ADD CONSTRAINT notifications_kind_check CHECK (kind IN ('booking_created', 'consultation_booked_admin', 'booking_rescheduled', 'booking_cancelled', 'reminder', 'failed_job_alert', 'support_message_admin', 'payment_confirmed', 'refund_processed'));

ALTER TABLE admin_actions
    DROP CONSTRAINT admin_actions_action_type_check,
    ADD CONSTRAINT admin_actions_action_type_check CHECK (action_type IN ('confirm_booking', 'cancel_booking', 'complete_booking', 'grant_item_access', 'issue_refund', 'record_expense', 'block_user', 'unblock_user', 'reschedule_booking', 'close_support_chat', 'assign_subadmin', 'revoke_subadmin', 'delete_user', 'create_gift_coupon', 'revoke_gift_coupon', 'publish_item', 'delete_item', 'archive_item', 'create_item', 'update_item', 'approve_item', 'restore_user', 'add_notes', 'set_no_show'));

DROP INDEX idx_support_chats_user_id;

ALTER TABLE support_chats
    DROP COLUMN closed_at;

ALTER TABLE support_messages
    DROP CONSTRAINT support_messages_reply_to_fkey,
    DROP CONSTRAINT support_messages_chat_id_id_unique,
    DROP COLUMN reply_to_message_id,
    DROP COLUMN email_queued_at;
