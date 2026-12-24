-- A deleted account keeps its email. Fails if two rows already share one: resolve them first.
-- Not CONCURRENTLY: users is small (not in production), and one file swaps the indexes in one transaction.
CREATE UNIQUE INDEX idx_users_email_unique
    ON users(LOWER(email));

DROP INDEX idx_users_email_active_unique;
