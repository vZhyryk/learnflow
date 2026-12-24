# LearnFlow

![Go](https://img.shields.io/badge/Go-1.26.12-00ADD8?style=flat&logo=go&logoColor=white)
![TypeScript](https://img.shields.io/badge/TypeScript-6.0-3178C6?style=flat&logo=typescript&logoColor=white)
![Vue 3](https://img.shields.io/badge/Vue-3.5-4FC08D?style=flat&logo=vue.js&logoColor=white)
![Nuxt](https://img.shields.io/badge/Nuxt-4.4-00DC82?style=flat&logo=nuxt.js&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-17-4169E1?style=flat&logo=postgresql&logoColor=white)
![Redis](https://img.shields.io/badge/Redis-7-DC382D?style=flat&logo=redis&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?style=flat&logo=docker&logoColor=white)
![Status](https://img.shields.io/badge/Status-In%20Development-orange?style=flat)

> A production-like learning SaaS platform — built to practice clean architecture, event-driven systems, and full-stack engineering at production depth.

---

## Overview

LearnFlow is a **personal engineering project** simulating a real SaaS platform for online learning content and 1:1 consultations. It is deliberately scoped and architected as a production system — not a tutorial app — to exercise patterns that matter in professional backend and full-stack work.

The platform covers the full lifecycle of a learning product: course catalog, video/book/presentation content delivery, consultation booking with availability management, payment processing (Stripe + Przelewy24), notifications, analytics, admin tooling, and P&L reporting.

**What this project is for:**

- Practicing clean architecture and strict dependency rules in Go
- Building event-driven workflows with a transactional outbox pattern
- Working with a real relational schema (42 tables) designed for production constraints
- Integrating external services (SMTP email and Prometheus/Grafana today; Stripe, Przelewy24 and Cloudflare R2 planned)
- SSR frontend with Nuxt 4, Pinia, and a strict layered architecture (frontend work starts in Phase 5)

**Current status:** Phase 4 of 9 is in progress. Phases 1–3 are complete (Phase 3, Courses, Content & Admin: courses, content, articles, reviews, notes, admin users/announcements/audit trail; its leftover items moved to later phases). **Phase 4 — Consultation Event Flow:** slots, briefs, bookings (create, reschedule, cancel), booking emails, reminders (24 h and 3 h before), the failed-job alerts (digest and critical), the notification inbox and the activity history are done; the worker metrics and the content completion with course progress are done as well. Phase 2 (Auth & Users): JWT sessions, email flows, event-driven workers, unit + real-Postgres integration test coverage.

---

## Architecture

LearnFlow is a **modular monolith** following Clean Architecture with a strict inward dependency rule. Each domain module is self-contained and follows the same four-layer structure:

```
HTTP Request
      │
      ▼
┌─────────────────────────────────────────────────┐
│  Transport Layer  (net/http, no frameworks)      │
│  Handlers · Middleware · Route registration      │
└────────────────────────┬────────────────────────┘
                         │  calls
                         ▼
┌─────────────────────────────────────────────────┐
│  Service Layer                                   │
│  Business logic · Validation · Event emission   │
└────────────────────────┬────────────────────────┘
                         │  calls
                         ▼
┌─────────────────────────────────────────────────┐
│  Repository Layer                                │
│  Raw SQL (pgx/v5) · No ORM                      │
└────────────────────────┬────────────────────────┘
                         │  reads/writes
                         ▼
┌─────────────────────────────────────────────────┐
│  Domain Layer                                    │
│  Types · Interfaces · Constants · No imports     │
└────────────────────────┬────────────────────────┘
                         │
              ┌──────────┴──────────┐
              ▼                     ▼
        PostgreSQL 17           Redis 7
```

**Dependency rule:** each layer only imports inward. `domain/` imports nothing from the project except dependency-free leaf packages (`shared/validator`, `shared/pagination`, `shared/ptr`, `audit/domain`). `repository/` imports only `domain/` + infrastructure. `service/` imports `domain/` + `repository/` + `events/`. `transport/` imports `service/` + `infrastructure/`.

**Entrypoints:**

| Binary    | Path           | Role                       |
| --------- | -------------- | -------------------------- |
| `api`     | `cmd/api/`     | HTTP API server            |
| `worker`  | `cmd/worker/`  | Async event processor      |
| `migrate` | `cmd/migrate/` | Database migrations runner |

---

## Tech Stack

| Layer                | Technology                                    | Notes                                                 |
| -------------------- | --------------------------------------------- | ----------------------------------------------------- |
| **Language**         | Go 1.26.12                                    | `net/http`, `context`, `pgx/v5` — no frameworks       |
| **Frontend**         | Nuxt 4 + Vue 3.5 + TypeScript 6               | SSR, Pinia, Tailwind CSS 4                            |
| **Database**         | PostgreSQL 17                                 | UUID PKs, soft deletes, bigint cents, partial indexes |
| **Cache / Queue**    | Redis 7                                       | Event queue (BLPop), outbox relay                     |
| **Migrations**       | golang-migrate                                | Sequential `.up.sql` / `.down.sql`                    |
| **Object Storage**   | Cloudflare R2 (prod) · MinIO (local)          | S3-compatible, swappable via env (client planned)     |
| **Email**            | SMTP (`gopkg.in/mail.v2`)                     | Worker-side mailer, HTML templates; Resend planned (ADR-002) |
| **Payments**         | Stripe + Przelewy24 (planned, Phase 7)        | Card + BLIK/bank transfer (PL market)                 |
| **Observability**    | Prometheus + Grafana                          | API and worker metrics on `/metrics`; Grafana dashboards provisioned |
| **Testing**          | GoConvey · Vitest · Playwright                | Unit + real-Postgres/Redis integration + e2e          |
| **Linting**          | golangci-lint (24 linters) · oxlint + ESLint  | Strict configs, CI-enforced                           |
| **Containerization** | Docker Compose                                | Dev, observability, and full-stack profiles           |

---

## Domain Modules

The backend lives under `backend/internal/`. Status as of 2026-12-24:

| Module            | Status      | Responsibility                                                                                    |
| ----------------- | ----------- | ------------------------------------------------------------------------------------------------- |
| `auth/`           | ✅ done     | JWT sessions (refresh rotation with 20 s reuse grace, replay detection, brute-force lock), email verification, password reset, email change, account recovery |
| `users/`          | ✅ done     | User accounts, profiles (avatar, phone), notification preferences                                 |
| `courses/`        | ✅ done     | Course catalog (draft/published/archived), SEO metadata, landing pages                            |
| `content/`        | ✅ done     | Learning content items (video, book, presentation), completion tracking, individual access grants |
| `review/`         | ✅ done     | Course/content/article reviews & ratings — CRUD (own + admin), aggregate stats, access-checked    |
| `article/`        | ✅ done     | Admin-managed articles (draft/published), SEO metadata, soft delete, public SSR pages             |
| `notes/`          | ✅ done     | Personal notes, optionally linked to a course or content item; CRUD, search by title/body         |
| `admin/`          | 🔄 partial  | User management (block/delete/role), announcements, audit trail; consultations and DLQ endpoints pending  |
| `audit/`          | ✅ done     | Append-only admin audit trail written in the same transaction as the domain change                |
| `access/`         | ✅ done     | Course/content access predicates shared by review, notes, content and progress modules                      |
| `events/`         | ✅ done     | Event types and payloads, outbox publisher                                                        |
| `worker/`         | ✅ done     | Outbox/DLQ pollers, email workers, booking reminders, announcement fan-out, booking expiry, data cleanup |
| `shared/`         | ✅ done     | Cross-cutting: context helpers, error types (`ErrNotFound`, `ErrForbidden`), pagination, validator, tokens, mailer, testutil |
| `infrastructure/` | ✅ done     | DB (pgx), Redis, logger, env config, sanitizer, metrics, bootstrap, retry                         |
| `consultations/`  | 🔄 partial  | 1:1 booking: generated slots, briefs, bookings, reschedule/cancel, admin actions, reminders (24h + 3h) — Phase 4 |
| `notifications/`  | 🔄 partial  | In-app inbox (list, mark read); emails and reminders run through `worker/` — Phase 4              |
| `activity/`       | ✅ done     | User activity history (`activity_log`), `GET /api/v1/history`; booking events written in the service transaction |
| `progress/`       | ✅ done     | Content completion (`POST /api/v1/content/{id}/complete`), course progress % (`GET /api/v1/users/courses`, `/users/courses/{slug}`), admin per-user progress — Phase 4 |
| `app/`            | ⬜ scaffold | App-level shared logic                                                                            |
| `payments/`       | 📋 planned  | Stripe + Przelewy24, course/content access, gift coupons, admin refunds — no directory yet        |
| `analytics/`      | 📋 planned  | UTM attribution, user activity tracking — no directory yet                                        |
| `pnl/`            | 📋 planned  | P&L reporting — monthly + per-course, expenses, campaign costs, ROAS — no directory yet           |

----------------- | ------------------------------------------------------------------------------------------------- |
| `auth/`           | JWT sessions (refresh rotation, reuse detection, brute-force lock), email verification, password reset, email change, account recovery |
| `users/`          | User accounts, profiles (avatar, phone), notification preferences                                 |
| `courses/`        | Course catalog (draft/published/archived), SEO metadata, landing pages, reviews & ratings         |
| `content/`        | Learning content items (video, book, presentation), completion tracking, individual access grants |
| `consultations/`  | 1:1 session booking, availability slot management, rescheduling                                   |
| `payments/`       | Stripe + Przelewy24 integration, course/content access, gift coupons, admin refunds               |
| `notifications/`  | In-app notification inbox; emails, booking reminders (24h + 3h) and alerts are workers in `worker/` |
| `analytics/`      | UTM attribution, user activity tracking                                                           |
| `pnl/`            | P&L reporting — monthly + per-course, expenses, campaign costs, ROAS                              |
| `admin/`          | User management (deactivate/delete/role), announcements, full audit trail                         |
| `notes/`          | Personal notes linked to course or content item, CRUD, full-text search                           |
| `articles/`       | Admin-managed articles (draft/published), SEO metadata, soft delete, public SSR pages             |
| `activity/`       | Activity log — user action history (`activity_log` table), `GET /api/v1/history`                  |
| `app/`            | Shared app-level logic and bootstrap                                                              |
| `shared/`         | Cross-cutting: JWT middleware, error types (`ErrNotFound`, `ErrForbidden`), pagination            |
| `infrastructure/` | DB, Redis, logger, config, storage, email, sanitizer, metrics                                     |

---

## Key Engineering Decisions

### No ORM — Raw SQL Only

All database access uses `pgx/v5` (native pgx interfaces behind `db.QueryRunner`) with named query constants; statement caching is handled by pgx. This is a deliberate constraint: it forces explicit understanding of query plans, index usage, and transaction boundaries — skills that ORM abstractions obscure.

### No HTTP Framework

Only Go's stdlib `net/http`. Middleware is written as `http.Handler` wrappers. Route matching uses the standard mux. This keeps the transport layer thin, testable, and free of framework coupling.

### Strict Logging Policy

Logging only happens in handlers and workers — never in service or repository layers. This keeps business logic pure, avoids log noise from internal retries, and makes log context (request ID, user, endpoint) always available at the boundary where it belongs.

### Architecture Decision Records

Key infrastructure and security choices are documented as ADRs in `docs/adr/`:

| ADR                                                   | Decision                                      | Rationale                                                                                                            |
| ------------------------------------------------------ | ---------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| [001](docs/adr/001-storage-provider.md)                | Cloudflare R2 + MinIO                          | S3-compatible API — no vendor lock-in; local dev parity                                                              |
| [002](docs/adr/002-email-provider.md)                  | Resend + stub provider (planned)                         | Interface-driven — swap provider without touching business logic                                                    |
| [003](docs/adr/003-payment-providers.md)               | Stripe + Przelewy24                            | Card + BLIK/bank transfer for the Polish market; outbox for webhook reliability                                      |
| [004](docs/adr/004-jwt-session-security.md)            | JWT blocklist + zero-downtime secret rotation  | Redis JTI blocklist for instant logout; dual-secret validation rotates `JWT_SECRET` without invalidating live sessions |
| [005](docs/adr/005-refresh-token-replay-detection.md)  | Refresh token rotation + replay detection      | Reuse of a rotated-out refresh token (theft or race) revokes all sessions for that user                              |
| [006](docs/adr/006-fail-closed-rate-limiting.md)       | Rate limiter fails closed on Redis error       | A Redis outage blocks `/auth/*` rather than silently disabling brute-force protection                               |

### Security & Reliability Mechanisms

Beyond the ADRs above, a few deliberate, non-obvious decisions worth calling out:

- **Timing-safe login** — a precomputed dummy bcrypt hash is compared even when the email doesn't exist, so response time can't reveal whether an account is registered ([ADR-004](docs/adr/004-jwt-session-security.md))
- **`SELECT ... FOR UPDATE SKIP LOCKED`** on the outbox poller — multiple worker instances can poll `event_outbox` concurrently without claiming the same row twice
- **Compile-time repository contract enforcement** (`make lint_repo_interfaces`) — every repository package must declare `var _ domain.XRepository = (*Repository)(nil)`, since no linter catches a silently-missing interface assertion
- **Non-root containers** — `api`, `worker`, and `migrate` all run as `app:app` (uid 1000), not root
- **Secrets never hit `argv`** — `SONAR_TOKEN` is written to a `chmod 600` temp file and passed via `docker run --env-file`, not `-e KEY=value` (which leaks through `ps`/`/proc/<pid>/cmdline`)

---

## Event System

LearnFlow uses the **Transactional Outbox Pattern** to guarantee reliable event delivery even if Redis is temporarily unavailable.

```
Business Operation (e.g. a course grant, or POST /briefs in Phase 4)
        │
        ▼
  Database Transaction
  ┌──────────────────────────────┐
  │  INSERT into domain table    │
  │  INSERT into event_outbox    │  ← same transaction
  └──────────────────────────────┘
        │
        ▼
  Outbox Worker (polls status = 'pending')
        │
        ▼
  Redis Queue  ──►  Domain Worker (BLPop, 5s timeout)
                          │
               ┌──────────┴──────────┐
               ▼                     ▼
         Downstream action     Send Notification
         (e.g. booking)        (e.g. confirmation email)
```

**Worker observability:** Prometheus scrapes the worker on port 9091; the busy ratio, queue lengths and dead-letter backlog are on the *Workers and queues* dashboard.

**Worker resilience:** outbox entries stay `pending` and are retried with exponential backoff, and only become `failed` after 3 attempts. Email workers retry 3× with exponential backoff and jitter, then write to the Dead Letter Queue (`failed_jobs` table); the DLQ retry worker re-drives unresolved entries (`resolved_at IS NULL`, up to 6 attempts), and they are listed via the admin API (`GET /api/v1/admin/dlq`). A failed email that carries a one-time token is stored redacted (user id, expiry, token hash) as a terminal row, because it cannot be re-sent. On SIGTERM the worker waits up to 30 s for its goroutines (the dev compose gives the container 40 s before SIGKILL).

Event type constants live in `internal/events/types.go`; payload structs in `internal/events/payloads.go`.

---

## Database Design

The schema spans 41 tables, designed for PostgreSQL 17+ with production-grade constraints.

**Design principles applied throughout:**

| Principle            | Implementation                                                                              |
| -------------------- | ------------------------------------------------------------------------------------------- |
| UUID primary keys    | `DEFAULT gen_random_uuid()` — generated in DB, not application                              |
| Immutable money      | `bigint` in cents everywhere — no `float64` for financial amounts                           |
| Soft deletes         | `deleted_at timestamptz` on 10 tables; every query filters `WHERE deleted_at IS NULL`        |
| Enum-like fields     | `text NOT NULL` + named `CHECK` constraint — readable without an enum type                  |
| Partial indexes      | Sparse columns, pending-status queues, active-record lookups — avoids scanning deleted rows |
| Deferred constraints | `DEFERRABLE INITIALLY DEFERRED` on position UNIQUE — allows in-transaction position swaps   |
| Transactional Outbox | `event_outbox` written in the same transaction as domain operations                         |

The annotated schema is in [`infrastructure/postgres/init/explain_init.sql`](infrastructure/postgres/init/explain_init.sql) with inline rationale for every design decision. A visual DBML model is at [`docs/DATABASE_SCHEMA.dbml`](docs/DATABASE_SCHEMA.dbml).

---

## Observability

The observability stack runs as a separate Docker Compose profile:

- **Prometheus** — scrapes the API (`api:9092`), the worker (`worker:9091`) and cAdvisor; evaluates the alert rules in `infrastructure/prometheus/rules/`
- **Alertmanager + Mailpit** — firing alerts are emailed; locally the mails are caught by Mailpit at `http://localhost:8025` (Alertmanager UI on `http://localhost:9093`, Prometheus on `http://localhost:9090`)
- **Metrics** — request rate, errors and latency by route; worker results, busy ratio and durations; queue, outbox and dead-letter backlogs; business counts; Go, process, pool and container resources
- **Grafana** — three provisioned dashboards (workers and queues, resources, API and business) at `http://localhost:3001`
- `pg_stat_statements` is loaded in Postgres, but `postgres_exporter` is not wired up yet

```bash
make run_obs          # start observability stack only (Prometheus + Alertmanager + Mailpit + Grafana + cAdvisor; the dev network must exist)
make run_full         # dev stack, then the observability stack
make lint_prometheus  # validate the Prometheus config and alert rules
```

The metric catalog, the scaling signals and the alert rules are described in [docs/observability.md](docs/observability.md).

---

## CI/CD

GitHub Actions runs tests, linters, coverage gates, migration and config checks, a secret scan and image builds. An advisory Gemini review comments on pull requests after they pass. Details: [docs/ci.md](docs/ci.md).

---

## Getting Started

### Prerequisites

- Docker + Docker Compose
- Go 1.26.12+
- Node.js 22+
- Make

### Quick Start

```bash
# Clone
git clone https://github.com/VZhyryk/learnflow.git
cd learnflow

# Copy environment config
cp .env.example .env

# Start the full stack (PostgreSQL, Redis, MinIO, backend, frontend) — runs in the foreground
make run

# In a second terminal: apply database migrations
make migrate
```

The API is available at `http://localhost:8080`, the frontend at `http://localhost:3000`, and MinIO console at `http://localhost:9001`.

### Environment Variables

Key variables from `.env.example`:

| Variable            | Default          | Description                       |
| ------------------- | ---------------- | --------------------------------- |
| `PORT`              | `8080`           | Backend HTTP port (host mapping)  |
| `FRONTEND_PORT`     | `3000`           | Nuxt SSR port                     |
| `DB_HOST` / `DB_NAME` / `DB_USER` | `postgres` / `learnflow` / `postgres` | PostgreSQL connection (DSN is built from these) |
| `DB_PASSWORD`       | `postgres`       | **Must be set explicitly outside local dev** — `docker-compose.dev.yml` falls back to the well-known `postgres` if unset |
| `REDIS_ADDR`        | `redis:6379`     | Redis address                     |
| `REDIS_PASSWORD`    | —                | Required by `docker-compose.dev.yml`; production also requires an explicit `REDIS_TLS` |
| `JWT_SECRET`        | — (empty)        | Must be set; no built-in default  |
| `CORS_TRUSTED_ORIGINS` | `http://localhost:3000` outside production | Required and https-only in production |
| `SMTP_HOST` / `SMTP_PORT` / `SMTP_USERNAME` / `SMTP_PASSWORD` / `SMTP_SENDER` | `SMTP_HOST` = `stub` | Email delivery (worker); the `stub` host needs no credentials and is refused in production, any other host needs username, password and sender |
| `SLOT_TIME_ZONE` | `Europe/Warsaw` | Time zone the consultation slot schedule is written in |
| `FAILED_JOB_DIGEST_INTERVAL` | `3h`    | How often the worker emails the admins the new dead-letter queue failures (Go duration; nothing new, no email) |
| `API_METRICS_ADDR` | `:9092`        | Where the API serves `/metrics` for Prometheus, apart from the public port; keep it off the public network |
| `WORKER_METRICS_ADDR` | `:9091`        | Where the worker serves `/metrics` for Prometheus; keep it off the public network |
| `WORKER_REDIS_POOL_SIZE` | `40` (dev compose) | Redis pool of the worker: each of its ~24 workers blocks one connection, so it must be larger than that |
| `SONAR_DB_PASSWORD` | `sonar`        | Password of the `sonar` user of the Postgres that SonarQube and the integration tests share (`docker-compose.tests.yml`) |
| `GRAFANA_PORT` / `GRAFANA_ADMIN_PASSWORD` | `3001` / `admin` | Host port and admin password of Grafana (set the password outside local development) |
| `BASE_URL`          | — (required)     | Public URL used in email links (worker); absolute http(s) URL without a trailing slash, https in production — the worker refuses to start otherwise |
| `STORAGE_ENDPOINT`  | `http://localhost:9000` | MinIO (local) / R2 (prod); client not implemented yet |
| `STRIPE_SECRET_KEY` | —                | Stripe secret API key (Phase 7)   |
| `P24_MERCHANT_ID`   | —                | Przelewy24 merchant ID (Phase 7)  |

---

## Development Commands

```bash
# Dev stack
make run                      # full stack via Docker Compose
make stop                     # stop the dev stack
make logs                     # tail container logs
make run_no_docker            # infra in Docker, backend locally

# Database
make migrate                  # apply all pending migrations
make migrate_down             # roll back the last migration

# Testing
make run_test_coverage_backend   # Go tests with coverage report
make run_test_coverage_frontend  # Vue/TS tests with coverage report
make test_integration         # real-Postgres/Redis integration tests (-tags=integration)
make test_integration_coverage  # integration tests + merged coverage gate (min 92%)
make test_integration_down    # stop the integration test stack

# Linting
make lint_backend             # golangci-lint (24 linters)
make lint_frontend            # oxlint + ESLint

# Observability
make run_obs                  # Prometheus + Grafana
make run_full                 # dev + observability

# Database backup
make backup                   # create timestamped backup
make backup_list              # list backups in MinIO
make restore FILE=learnflow_YYYYMMDD_HHMMSS.sql.gz  # restore from MinIO backup into an empty database
```

Rollback limit: `000018` down cannot run once `consultation_slots` has rows (the restored `created_by_user_id` has no value to backfill). `000019` down rewrites data: `no_show` bookings become `completed`, and all but the newest brief of a slot are marked `failed`.

**Single package test:**

```bash
cd backend && go test ./internal/auth/service/... -run TestName -v
```

**Frontend type check:**

```bash
cd frontend && npm run type-check
```

---

## Project Roadmap

| Phase | Focus                                                                        | Status         |
| ----- | ---------------------------------------------------------------------------- | -------------- |
| 1     | Backend foundation — project structure, infrastructure, CI                   | ✅ Complete    |
| 1.1   | Spike — physical data model and database schema                              | ✅ Complete    |
| 2     | Auth & Users — JWT, registration, verification, profiles                     | ✅ Complete    |
| 2.2   | 2FA / TOTP (future)                                                          | ⬜ Planned     |
| 3     | Courses, Content & Admin — catalog, content, reviews, notes, announcements   | ✅ Complete — leftovers moved to later phases |
| **4** | **Consultation Event Flow — brief → workers → booking → rescheduling → notifications** | **🔄 In Progress** |
| 4.1   | Support Chat — WebSocket server, real-time messaging, subadmin role          | ⬜ Planned     |
| 5     | Frontend Auth & Shell — Nuxt SSR auth forms, JWT state, protected routing    | ⬜ Planned     |
| 6     | Frontend Content, Consultations & Admin — views, brief form, admin panel     | ⬜ Planned     |
| 6.1   | Spike — course discounts and coupons                                         | ⬜ Planned     |
| 7     | Payments & Course Access — Stripe, Przelewy24, webhooks, UTM attribution     | ⬜ Planned     |
| 8     | Frontend SEO & Course Pages — landing pages, SEO meta, GA4, Cookiebot        | ⬜ Planned     |
| 9     | P&L & Analytics — expenses, Google Ads import, P&L views, ROAS               | ⬜ Planned     |

---

## Project Structure

```
learnflow/
├── backend/
│   ├── cmd/
│   │   ├── api/            # HTTP server entrypoint
│   │   ├── worker/         # Event worker entrypoint
│   │   └── migrate/        # Migration runner
│   ├── internal/
│   │   ├── auth/           # }
│   │   ├── users/          # } Domain modules
│   │   ├── courses/        # } (transport → service → repository → domain)
│   │   ├── ...             # }
│   │   ├── shared/         # Cross-cutting concerns
│   │   ├── infrastructure/ # DB, Redis, logger, env config, sanitizer, metrics
│   │   ├── events/         # Event types and payloads
│   │   └── worker/         # Pollers, email workers, cleanup, BLPop consumers
│   └── migrations/         # Sequential .up.sql / .down.sql files
├── frontend/
│   └── app/                # Nuxt 4 app — only app.vue so far; pages, components,
│                           # composables and stores arrive in Phase 5
├── infrastructure/
│   ├── docker/             # Docker Compose configs (dev, no_docker, observability, tests)
│   ├── backup/             # pg_dump backup + restore container
│   ├── grafana/            # Provisioning and dashboards
│   ├── postgres/init/      # Annotated reference schema
│   └── prometheus/         # Prometheus scrape config and alert rules
├── .github/                # Workflows, CI scripts and review rules
├── docs/
│   ├── adr/                # Architecture Decision Records
│   ├── ci.md               # CI workflows and the Gemini review
│   └── DATABASE_SCHEMA.dbml
└── makefile
```

---

## Skills Demonstrated

- **Clean Architecture** in Go — strict layer boundaries, interface-driven design, no global state
- **Event-driven systems** — transactional outbox, Redis-backed async workers, DLQ handling
- **Relational database design** — normalization, constraint design, partial indexes, soft deletes at scale
- **Full-stack SSR** — Nuxt 4 server-side rendering, composable data-fetching layer, Pinia (planned, Phases 5–8)
- **Payment integration** — Stripe webhooks, Przelewy24, idempotency via outbox pattern (planned, Phase 7)
- **Observability** — Prometheus instrumentation, Grafana stack, structured JSON logging
- **Production hygiene** — golangci-lint (24 linters), oxlint + ESLint strict, migration safety rules, ADRs
- **Test discipline** — GoConvey unit suite plus real-Postgres/Redis integration tests exercising full BLPop → process → retry → DLQ worker flows; merged unit + integration coverage ~94%, CI-gated at 92%

---

_LearnFlow is a personal learning project. It is not a live product._
