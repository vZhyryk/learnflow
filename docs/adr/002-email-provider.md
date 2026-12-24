# ADR-002: Email Provider

**Status:** Accepted, but the implementation differs (checked 2026-11-19) — see "Implementation status"

## Context

Email is needed for: email confirmation after registration, password reset, notifications (booking_confirmed, payment_confirmed, refund_processed, reminder). The backend sends via SMTP or an HTTP API.

## Decision

**Resend** (resend.com) — HTTP API + SMTP relay.

Rationale:
- Free tier: 3,000 emails/month, 100/day — sufficient for an MVP
- Simple Go SDK (`github.com/resend/resend-go/v2`) or plain HTTP — minimal dependency footprint
- SMTP relay — usable with plain `net/smtp` if we want to avoid the SDK
- Transactional email with good deliverability
- Dashboard with per-email logs — convenient for debugging

Configuration via env:
```
EMAIL_PROVIDER=resend
RESEND_API_KEY=
EMAIL_FROM=noreply@learnflow.com
```

## Consequences

- For local dev — `delivery_status = 'stubbed'` in the `notifications` table; the real sender is never invoked
- The notification worker checks the `EMAIL_PROVIDER` env var — if `stub`, it logs the send and marks it `stubbed`
- Changing providers only requires swapping the implementation behind the `EmailSender` interface; the rest of the code is untouched

## Implementation status (2026-11-19)

- Mail is sent over SMTP with `gopkg.in/mail.v2` (`internal/shared/mailer`); Resend and `github.com/resend/resend-go` are not used.
- Configuration is `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_SENDER` (`cmd/worker/main.go`); `EMAIL_PROVIDER`, `RESEND_API_KEY` and `EMAIL_FROM` do not exist. `SMTP_HOST` defaults to `stub`, and a production guard refuses it there. The stub host needs no username, password or sender; any other host needs all three. The worker also validates `BASE_URL` (absolute http(s) URL, https in production) because email links are built from it.
- `delivery_status = 'stubbed'` is not implemented: the allowed values are `pending | skipped | sent | failed`.
- There is no `EmailSender` interface; the worker uses the concrete `*mailer.Mailer`.
- The decision itself (an external transactional email service, SMTP-compatible) still holds: Resend can be used as the SMTP relay by changing the `SMTP_*` values.

## Update 2026-11-27

- Transport: SMTP mailer (`internal/shared/mailer`). No stub provider exists; the `SMTP_HOST` stub default is only a startup placeholder refused in production. Resend for prod is still open.
- Notifications: no `NotificationWorker` and no `send_notification` event. Each per-event email worker checks `notification_preferences` and writes its `notifications` row once with the final status (`skipped`, `sent`, or `failed` after 3 retries). `in_app` rows are inserted in the business transaction with `delivery_status = sent`.
- Reminders and re-engagement: booking reminders are planned as `booking_reminders` rows with the booking and published by `BookingReminderPoller`.
