Project facts:
- Learning SaaS: Go backend, Nuxt frontend, PostgreSQL, Redis. Workers consume Redis queues; delivery is at-most-once.
- Look for: broken access control, missing ownership checks, secrets or personal data in logs or responses, races, lost or duplicated events, errors that are swallowed, unbounded growth.
- Linters, type checks and tests already run: do not report what they catch.
- Intentional, do not report: admins and subadmins may block or free any consultant's slots (audited).
- Intentional, do not report: the review comment limit counts the untrimmed length, as the database check does.
