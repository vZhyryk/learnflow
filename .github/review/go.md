Go conventions:
- Layers depend inward only: transport -> service -> repository -> domain.
- pgx with $N placeholders, never string concatenation. A missing row is pgx.ErrNoRows mapped to ErrNotFound.
- Logging only in handlers and workers.
- Check transactions: every statement of one operation uses the tx from ctx; lock order is consistent.
- Intentional, do not report: Redis writes that mirror an account state (user_blocked, role_revoked) run inside the DB transaction as its last step.
- Intentional, do not report: internal/auth/service uses action-based error prefixes ("login: %w").
