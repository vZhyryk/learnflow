-- client_message_id makes a resent chat message a no-op.
-- support_messages is new and unreleased, so the index is created here, not CONCURRENTLY.
ALTER TABLE support_messages
    ADD COLUMN client_message_id uuid;

CREATE UNIQUE INDEX idx_support_messages_sender_id_client_message_id_unique
    ON support_messages(sender_id, client_message_id) WHERE client_message_id IS NOT NULL;
