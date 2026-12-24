DROP INDEX idx_failed_jobs_failed_at_unalerted;

ALTER TABLE failed_jobs
    DROP COLUMN alerted_at;
