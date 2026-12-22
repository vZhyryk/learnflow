-- failed_jobs is the dead-letter queue and stays small, so the index is built without CONCURRENTLY in the same transaction
-- as the column (the small-table exception of db-conventions.md). NULL means the row has not been reported to the admins yet.
ALTER TABLE failed_jobs
    ADD COLUMN alerted_at timestamptz;

CREATE INDEX idx_failed_jobs_failed_at_unalerted
    ON failed_jobs(failed_at) WHERE alerted_at IS NULL;
