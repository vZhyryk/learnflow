-- notifications is a Phase 4 table and still small, so the indexes are built and dropped without CONCURRENTLY in one
-- transaction (the small-table exception of db-conventions.md). The feed and the unread count read only in-app rows, so the
-- partial indexes keep the email records, the bulk of the table, out of them and replace the unfiltered ones.
CREATE INDEX idx_notifications_user_id_created_at_in_app
    ON notifications(user_id, created_at DESC) WHERE channel = 'in_app';

CREATE INDEX idx_notifications_user_id_unread_in_app
    ON notifications(user_id) WHERE channel = 'in_app' AND read_at IS NULL;

DROP INDEX idx_notifications_user_id_created_at;

DROP INDEX idx_notifications_user_id_unread;
