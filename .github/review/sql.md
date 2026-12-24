SQL and migrations:
- Soft-deletable tables (users, courses, content_items, course_reviews, content_reviews, user_notes, articles) need deleted_at IS NULL; admin "include deleted" list queries omit it on purpose.
- A deleted account keeps its email: the unique index on users covers deleted rows.
- Money is bigint cents.
- Migrations must not break running code; check that down exactly reverses up and that existing rows satisfy new constraints.
- A CONCURRENTLY index needs its own single-statement file.
