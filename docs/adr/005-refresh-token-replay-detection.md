# ADR-005: Refresh Token Rotation with Replay Detection

**Status:** Accepted

## Context

A long-lived refresh token that never changes is an attractive target: if it's stolen (XSS, log leak, MITM), the attacker gets access for the token's entire TTL, unnoticed by the legitimate user. Simple rotation (a new refresh token on every `/auth/refresh`) solves only part of the problem — without an additional check, a stolen token and the legitimate one are equally "valid" the moment they're used.

## Decision

Every `refresh_hash` in `user_sessions` is replaced with a new one after use, and the old one is moved to `previous_refresh_hash` (not deleted immediately). `Refresh` (`internal/auth/service/refresh.go`) looks the presented token up as a `previous_refresh_hash`:

1. **Reuse after the grace window** — a token that was already rotated out shows up again more than `refreshReuseGrace` (20 s) after the rotation (someone is using a stale copy) → the user's Redis tokens and all sessions are revoked (`RevokeAllUserSessions`).
2. **Reuse inside the grace window** — a lost response, a duplicate network retry or a second tab: treated as a retry and the session is rotated again, with no revocation.

A revocation is recorded with `revoke_reason = 'suspicious_activity'`, which gives the user a visible signal in their session list rather than a silent logout.

## Consequences

- A stolen refresh token is useful to an attacker exactly once — the first use by the legitimate user after the theft (or vice versa) invalidates the entire session pool, including the attacker's
- A legitimate duplicate request within the 20 s grace window does not revoke anything; a legitimate retry after the window is read as theft, and the client gets an explicit `401` and logs in again
- Requires keeping `previous_refresh_hash` instead of deleting the old hash immediately after rotation — an extra column and index (`idx_user_sessions_previous_refresh_hash`, migration 000003/000004)
