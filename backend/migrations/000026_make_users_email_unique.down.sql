CREATE UNIQUE INDEX idx_users_email_active_unique
    ON users(LOWER(email)) WHERE deleted_at IS NULL;

DROP INDEX idx_users_email_unique;
