CREATE INDEX idx_notifications_user_id_created_at
    ON notifications(user_id, created_at DESC);

CREATE INDEX idx_notifications_user_id_unread
    ON notifications(user_id) WHERE read_at IS NULL;

DROP INDEX idx_notifications_user_id_unread_in_app;

DROP INDEX idx_notifications_user_id_created_at_in_app;
