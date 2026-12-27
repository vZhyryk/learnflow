DROP INDEX idx_support_messages_sender_id_client_message_id_unique;

ALTER TABLE support_messages
    DROP COLUMN client_message_id;
