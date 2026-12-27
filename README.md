# LearnFlow

![Go](https://img.shields.io/badge/Go-1.26.12-00ADD8?style=flat&logo=go&logoColor=white)
![TypeScript](https://img.shields.io/badge/TypeScript-6.0-3178C6?style=flat&logo=typescript&logoColor=white)
![Vue 3](https://img.shields.io/badge/Vue-3.5-4FC08D?style=flat&logo=vue.js&logoColor=white)
![Nuxt](https://img.shields.io/badge/Nuxt-4.4-00DC82?style=flat&logo=nuxt.js&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-17-4169E1?style=flat&logo=postgresql&logoColor=white)
![Redis](https://img.shields.io/badge/Redis-7-DC382D?style=flat&logo=redis&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?style=flat&logo=docker&logoColor=white)
![Python](https://img.shields.io/badge/Python-CI%20scripts-3776AB?style=flat&logo=python&logoColor=white)
![Prometheus](https://img.shields.io/badge/Prometheus-Grafana-E6522C?style=flat&logo=prometheus&logoColor=white)
![CI](https://img.shields.io/badge/CI-GitHub%20Actions-2088FF?style=flat&logo=githubactions&logoColor=white)
![Status](https://img.shields.io/badge/Status-In%20Development-orange?style=flat)

> A production-like learning SaaS platform — built to practice clean architecture, event-driven systems, and full-stack engineering at production depth.

---

## Overview

LearnFlow is a **personal engineering project** simulating a real SaaS platform for online learning content and 1:1 consultations. It is scoped and built like a production system, not a tutorial app, to exercise patterns that matter in backend and full-stack work.

The product covers a course catalog, video/book/presentation content, consultation booking, notifications, analytics, admin tooling and, later, payments (Stripe + Przelewy24) and P&L reporting.

**Current status:** the backend for Phases 1–4 is done (auth, courses and content, admin, consultations with the event flow, progress, metrics, CI). **In progress: Phase 4.1, Support Chat**: chat API over REST and WebSocket with delivery between replicas and the unread email works, with alerts and a Grafana dashboard. The frontend starts in Phase 5 and payments in Phase 7.

### At a glance

| Area | Numbers |
| --- | --- |
| HTTP API | about 120 routes on stdlib `net/http` |
| Database | 42 tables, 26 migrations |
| Go code | about 29k lines, plus 58k lines of tests in 340 test files (67 files run against real Postgres/Redis) |
| Coverage | about 93 % merged unit + integration, CI gate at 92 % |
| Static analysis | 24 golangci-lint linters, ESLint, SonarCloud, govulncheck, gitleaks, actionlint |
| Monitoring | 23 Prometheus alert rules, 4 Grafana dashboards |
| CI | 3 GitHub Actions workflows, Python CI scripts with their own tests and `mypy --strict` |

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

**Dependency rule:** each layer only imports inward. `domain/` imports nothing from the project except dependency-free leaf packages (`shared/validator`, `shared/pagination`, `shared/ptr`, `audit/domain`). `repository/` imports only `domain/` + infrastructure. `service/` imports `domain/` + `repository/` + `events/` (and the stateless `stringsx` and `time` helpers). `transport/` imports `service/` + `infrastructure/`.

**Entrypoints:**

| Binary    | Path           | Role                       |
| --------- | -------------- | -------------------------- |
| `api`     | `cmd/api/`     | HTTP API server            |
| `worker`  | `cmd/worker/`  | Async event processor      |
| `migrate` | `cmd/migrate/` | Database migrations runner |

---

## Tech Stack

| Layer | Technology | Notes |
| --- | --- | --- |
| **Language** | Go 1.26.12 | `net/http`, `context`, `pgx/v5`; no frameworks |
| **Frontend** | Nuxt 4, Vue 3.5, TypeScript 6 | Nuxt UI, Pinia, Tailwind CSS 4; scaffold only so far |
| **Database** | PostgreSQL 17 | UUID keys, soft deletes, bigint amounts, partial indexes; golang-migrate |
| **Cache / queue** | Redis 7 | event queues (`BLPOP`), outbox relay, rate limits, token blocklist |
| **Email** | SMTP (`gopkg.in/mail.v2`) | worker-side mailer with HTML templates; Resend planned (ADR-002) |
| **Object storage** | Cloudflare R2 (prod), MinIO (local) | S3-compatible; client planned |
| **Payments** | Stripe, Przelewy24 | planned, Phase 7 |
| **Metrics** | Prometheus, cAdvisor | API, worker, pool, business and container metrics |
| **Dashboards, alerts** | Grafana, Alertmanager, Mailpit | provisioned from files in the repository |
| **Testing** | GoConvey, `testing` integration tags | Vitest is installed, the frontend has no tests yet |
| **Quality, security** | golangci-lint, ESLint, SonarCloud, govulncheck, gitleaks | run in CI |
| **CI** | GitHub Actions, actionlint, promtool, amtool | see [CI/CD](#cicd) |
| **Scripting** | Python (standard library only), Bash, Make | CI review and migration checks, backup and restore |
| **AI tooling** | Gemini API | advisory code review on pull requests and pushes |
| **Containers** | Docker, Docker Compose | dev, observability and test stacks; non-root images |

---

## Domain Modules

The backend lives under `backend/internal/`.

| Module | Status | Responsibility |
| --- | --- | --- |
| `auth/` | ✅ | JWT sessions (refresh rotation with a 20 s grace, replay detection, lock after failed logins), email verification, password reset, email change, account recovery |
| `users/` | ✅ | Accounts, profiles, notification preferences |
| `courses/` | ✅ | Catalog (draft/published/archived), SEO metadata |
| `content/` | ✅ | Content items (video, book, presentation), individual access grants |
| `article/` | ✅ | Admin-managed articles with SEO metadata and soft delete |
| `review/` | ✅ | Reviews and ratings for courses, content and articles; stats; access-checked |
| `notes/` | ✅ | Personal notes, optionally linked to a course or content item; search |
| `consultations/` | ✅ | Generated slots, briefs, bookings, reschedule and cancel, consultant actions |
| `notifications/` | ✅ inbox | In-app inbox; emails and reminders run in `worker/`; a user's support message notifies the staff |
| `support/` | 🔄 | Support chat: history, unread count, close and reopen over REST; messages, read marks and status over WebSocket |
| `activity/` | ✅ | User history (`GET /api/v1/history`); payment events come with Phase 7 |
| `progress/` | ✅ | Content completion and course progress, admin view per user |
| `admin/` | ✅ | Users (block, delete, role), access grants, announcements, dead-letter list, audit journal |
| `audit/` | ✅ | Append-only admin audit trail written in the same transaction as the change |
| `access/` | ✅ | Course and content access predicates shared by other modules |
| `events/` | ✅ | Event types, payloads, outbox publisher |
| `worker/` | ✅ | Outbox and dead-letter pollers, email workers, reminders, announcement fan-out, slot generation, failed-job alerts, cleanup |
| `shared/` | ✅ | Errors, pagination, validation, tokens, mailer, repository base, test utilities |
| `infrastructure/` | ✅ | Database, Redis, logger, env config, sanitizer, metrics, bootstrap, retry, WebSocket sessions and hub |
| `payments/`, `analytics/`, `pnl/` | 📋 | Planned (Phases 7 and 9), no code yet |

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
| [002](docs/adr/002-email-provider.md)                  | Resend (planned; SMTP today)                         | Interface-driven — swap provider without touching business logic                                                    |
| [003](docs/adr/003-payment-providers.md)               | Stripe + Przelewy24                            | Card + BLIK/bank transfer for the Polish market; outbox for webhook reliability                                      |
| [004](docs/adr/004-jwt-session-security.md)            | JWT blocklist + zero-downtime secret rotation  | Redis JTI blocklist for instant logout; dual-secret validation rotates `JWT_SECRET` without invalidating live sessions |
| [005](docs/adr/005-refresh-token-replay-detection.md)  | Refresh token rotation + replay detection      | Reuse of a rotated-out refresh token (theft or race) revokes all sessions for that user                              |
| [006](docs/adr/006-fail-closed-rate-limiting.md)       | Rate limiter fails closed on Redis error       | A Redis outage blocks `/auth/*` rather than silently disabling brute-force protection                               |
| [007](docs/adr/007-support-chat-transport.md)          | Support chat: JWT over WebSocket, Redis Pub/Sub | Same token as REST, re-checked on an open connection; works with several API replicas |

### Choices made while building

- **Booking is synchronous, notifications are not** — brief, booking and slot reservation commit in one transaction with their outbox rows; emails follow through the queue
- **One lock order** (booking → brief → slot) — two paths locking in opposite order produced a deadlock, now covered by concurrency tests
- **Reminders are stored, not computed** — rows are planned with the booking, so rescheduling and cancelling just replace or delete them
- **Failed jobs are reported as a digest** — one email every 3 hours with a CSV, immediate only for a worker panic or a burst

### Security & Reliability Mechanisms

Beyond the ADRs above, a few deliberate, non-obvious decisions worth calling out:

- **Timing-safe login** — a precomputed dummy bcrypt hash is compared even when the email doesn't exist, so response time can't reveal whether an account is registered ([ADR-004](docs/adr/004-jwt-session-security.md))
- **`SELECT ... FOR UPDATE SKIP LOCKED`** on the outbox poller — multiple worker instances can poll `event_outbox` concurrently without claiming the same row twice
- **Compile-time repository contract enforcement** (`make lint_repo_interfaces`) — every repository package must declare `var _ domain.XRepository = (*Repository)(nil)`, since no linter catches a silently-missing interface assertion
- **Non-root containers** — `api`, `worker`, and `migrate` all run as `app:app` (uid 1000), not root
- **Rate limits per route** in Redis (login 5/min per IP and email, registration 3/h, password reset 2/h), failing closed
- **Full token revocation** — a password or email change invalidates every access token issued before it
- **Log redaction** — properties pass through a sanitizer that removes passwords, tokens and authorization headers
- **Secrets never hit `argv`** — `SONAR_TOKEN` is written to a `chmod 600` temp file and passed via `docker run --env-file`, not `-e KEY=value` (which leaks through `ps`/`/proc/<pid>/cmdline`)

---

## Event System

LearnFlow uses the **Transactional Outbox Pattern** so an event is not lost when Redis is unavailable: it waits in the database until it can be published.

```
Business operation (e.g. a booking or an access grant)
        │
        ▼
  Database Transaction
  ┌──────────────────────────────┐
  │  INSERT into domain table    │
  │  INSERT into event_outbox    │  ← same transaction
  └──────────────────────────────┘
        │
        ▼
  Outbox poller (status = 'pending', FOR UPDATE SKIP LOCKED)
        │
        ▼
  Redis list per event type  ──►  Worker (BLPOP, 5s timeout)
                                        │
                              ┌─────────┴─────────┐
                              ▼                   ▼
                          send email       record notification
```

Delivery from Redis to a worker is at-most-once: a crash loses the message being processed (a shutdown puts it back).

**Worker observability:** Prometheus scrapes the worker on port 9091; the busy ratio, queue lengths and dead-letter backlog are on the *Workers and queues* dashboard.

**Worker resilience:** outbox entries stay `pending` and are retried with exponential backoff, and only become `failed` after 3 attempts. Email workers retry 3× with exponential backoff and jitter, then write to the Dead Letter Queue (`failed_jobs` table); the DLQ retry worker re-drives unresolved entries (`resolved_at IS NULL`, up to 6 attempts), and they are listed via the admin API (`GET /api/v1/admin/dlq`). A failed email that carries a one-time token is stored redacted (user id, expiry, token hash) as a terminal row, because it cannot be re-sent. On SIGTERM the worker waits up to 30 s for its goroutines (the dev compose gives the container 40 s before SIGKILL).

Event type constants live in `internal/events/types.go`; payload structs in `internal/events/payloads.go`.

---

## Database Design

The schema spans 42 tables, designed for PostgreSQL 17+ with production-grade constraints.

**Design principles applied throughout:**

| Principle            | Implementation                                                                              |
| -------------------- | ------------------------------------------------------------------------------------------- |
| UUID primary keys    | `DEFAULT gen_random_uuid()` — generated in DB, not application                              |
| Immutable money      | `bigint` in cents everywhere — no `float64` for financial amounts                           |
| Soft deletes         | `deleted_at timestamptz` on 8 tables; queries filter it, except admin lists that show deleted rows on purpose        |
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

| Workflow | When | What it runs |
| --- | --- | --- |
| `ci.yml` | pull request and push to `main` | govulncheck, repository interface checks, golangci-lint, race tests, integration tests with the coverage gate, frontend lint, type check and build, SonarCloud quality gate, config and migration checks, secret scan, Docker image builds, Gemini review |
| `push.yml` | pushes to branches without an open pull request | fast backend and frontend checks for changed parts, secret scan, a cheaper Gemini review |
| `gemini-review.yml` | called by both | the AI review |

- **Migration guard** (`.github/scripts/check_migrations.py`): fails when an applied migration changes, or a new one comes without the schema mirrors.
- **Gemini review:** business-logic-first prompt with project rules, batching by module, model fallback on quota errors, findings kept only when they quote a changed line, state cached between runs. It never fails the build.
- **Supply chain:** actions and tool images pinned to commit SHAs and digests, read-only default permissions.
- **No CD:** images are built to prove they build and are not published or deployed.

Details: [docs/ci.md](docs/ci.md).

---

## Getting Started

### Prerequisites

- Docker + Docker Compose
- Go 1.26.12+
- Node.js 22+
- Make

> **Known problem:** `minio/minio:latest` can no longer be pulled from Docker Hub or quay.io, so the dev stack fails on a machine that does not already have the image.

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
| `SUPPORT_REOPEN_WINDOW` | `720h` | How long a user may reopen their closed support chat (Go duration) |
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
make test_integration         # real-Postgres/Redis integration tests (-tags=integration)
make test_integration_coverage  # integration tests + merged coverage gate (min 92%)
make test_integration_down    # stop the integration test stack

# Linting
make lint_backend             # golangci-lint (24 linters)
make lint_frontend            # ESLint
make lint_repo_interfaces     # every repository asserts its interface
make lint_prometheus          # Prometheus, rules and Alertmanager config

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

**CI scripts:**

```bash
python3 -m unittest discover -s .github/scripts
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
| 4     | Consultation Event Flow — bookings, emails, reminders, notifications, history, progress, metrics | ✅ Complete |
| **4.1** | **Support Chat — WebSocket server, real-time messaging, subadmin role** | **🔄 In progress** |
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
│   │   ├── api/                  # HTTP server, router, middleware, rate limits
│   │   ├── worker/               # worker process entrypoint
│   │   └── migrate/              # migration runner
│   ├── internal/
│   │   ├── <module>/             # auth, users, courses, content, article, review, notes,
│   │   │                         # consultations, notifications, activity, progress, admin, support
│   │   │   ├── transport/http/   #   handlers and routes (support/ also has transport/ws)
│   │   │   ├── service/          #   business logic and events
│   │   │   ├── repository/       #   SQL
│   │   │   └── domain/           #   types, interfaces, validation
│   │   ├── access/  audit/       # access predicates, admin audit trail
│   │   ├── events/  worker/      # event contracts, pollers and consumers
│   │   ├── shared/               # cross-cutting packages
│   │   └── infrastructure/       # db, redis, logger, env, sanitizer, metrics, retry, ws
│   ├── migrations/               # NNNNNN_name.up.sql / .down.sql
│   └── Dockerfile                # api, worker and migrate targets
├── frontend/
│   ├── app/                      # Nuxt 4 app, only app.vue so far
│   ├── Dockerfile                # production image
│   └── Dockerfile.dev            # dev server, source mounted by Compose
├── infrastructure/
│   ├── docker/                   # Compose files: dev, no_docker, observability, tests
│   ├── prometheus/               # scrape config and alert rules
│   ├── alertmanager/             # alert routing
│   ├── grafana/                  # provisioning and dashboard JSON
│   ├── postgres/init/            # reference schema, plain and annotated
│   └── backup/                   # pg_dump and restore container
├── .github/
│   ├── workflows/                # ci, push, gemini-review
│   ├── scripts/                  # Python: review, migration check, tests
│   └── review/                   # review rules per file type
├── docs/                         # see below
└── makefile
```

---

## Documentation

| Document | Content |
| --- | --- |
| [docs/ci.md](docs/ci.md) | workflows, quality gates, the Gemini review |
| [docs/observability.md](docs/observability.md) | metric catalog, scaling signals, alerts |
| [docs/courses_module.md](docs/courses_module.md), [docs/content_module.md](docs/content_module.md) | lifecycle and HTTP contract |
| [docs/DATABASE_SCHEMA.dbml](docs/DATABASE_SCHEMA.dbml) | visual database model |
| [docs/adr/](docs/adr/) | architecture decision records |

---

## Known Limitations

- The frontend is a scaffold: no pages, no tests.
- Payments, file storage and analytics are not built.
- No deployment pipeline; the project has never run in production.
- `npm audit` reports critical findings in the frontend dependencies; CI only reports them.
- `/metrics` has no authentication and must stay on an internal network.

---

## Skills Demonstrated

**Backend (Go)**
- Clean Architecture in a modular monolith: strict layer boundaries, interface-driven design
- HTTP API on the standard library: middleware, authentication, roles, pagination, validation
- Concurrency: worker supervision, graceful shutdown, row locking, advisory locks, deadlock fixes

**Event-driven systems**
- Transactional outbox, Redis-backed workers, retries with backoff, dead-letter queue and alerts
- Idempotency and scheduled jobs (reminders, slot generation, cleanup)

**Databases**
- PostgreSQL schema design: constraints, partial and unique indexes, deferrable constraints, soft delete
- Hand-written SQL with pgx, safe migrations checked in CI

**Security**
- Refresh rotation with replay detection, token revocation, rate limiting, timing-safe login
- Audit trail, log redaction, secret and dependency scanning

**Testing**
- GoConvey unit tests with hand-written mocks, integration tests on real Postgres and Redis, concurrency tests, coverage gate

**DevOps and CI/CD**
- GitHub Actions: reusable workflows, matrix builds, caching, concurrency control, pinned actions
- Docker multi-stage non-root images, Compose environments, backup and restore

**Observability**
- Prometheus instrumentation, alert rules, Alertmanager, provisioned Grafana dashboards, structured JSON logs

**Python and AI tooling**
- Typed, tested standard-library scripts; an LLM code review with batching, retries, quota fallback and output filtering

**Planned:** Nuxt SSR frontend (Phases 5–8), payment integration with webhooks (Phase 7).

---

_LearnFlow is a personal learning project. It is not a live product._
