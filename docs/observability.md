# Observability

How the API and the worker are measured, where to look, and how to read the numbers when deciding to scale.

## How it works

Prometheus pulls text from `/metrics` of each process every 5 seconds and keeps the history; Grafana draws it; the alert rules are evaluated by Prometheus, shown in its UI (`Alerts`) and handed to the Alertmanager, which emails them (locally to Mailpit, see **Alert delivery**).

| Process | `/metrics` | Reached by |
|---------|-----------|------------|
| API | `api:9092` (own small server, `API_METRICS_ADDR`; the public `:8080` does not serve `/metrics`) | Prometheus job `api` |
| Worker | `worker:9091` (own small server, `WORKER_METRICS_ADDR`) | Prometheus job `worker` |
| Containers | cAdvisor `cadvisor:8080` | Prometheus job `cadvisor` |

The API and worker metrics ports are open inside the compose network only. `/metrics` has no authentication, so never publish them.

```bash
make run_rebuild      # the dev stack (creates the network)
make run_obs          # Prometheus :9090, Alertmanager :9093, Mailpit :8025, Grafana :3001 (admin / GRAFANA_ADMIN_PASSWORD, default admin), cAdvisor
make run_full         # both of the above in order
make lint_prometheus  # promtool check of the config and the alert rules (Docker)
```

Grafana opens at `http://localhost:3001` (3000 is the Nuxt dev server) with the folder **LearnFlow**: *Workers and queues*, *Resources*, *API and business*, *Support chat*. Dashboards and the data source are provisioned from `infrastructure/grafana/`; edit the JSON files, not the UI (`allowUiUpdates: false`).

## Metrics

All metrics are registered in `backend/internal/infrastructure/metrics`. The support sockets record through `*metrics.SocketMetrics`, workers through `*metrics.WorkerMetrics`, which `worker.AttachMetrics` hands to each of them. Both are nil-safe, so tests and tools run without metrics.

### Workers (`worker` process)

| Metric | Type | Labels | Meaning |
|--------|------|--------|---------|
| `worker_messages_total` | counter | `worker`, `result` | messages handled: `success`, `skipped` (opt-out), `duplicate`, `invalid`, `rejected` (could not be taken up), `failed` (retries exhausted); pollers: `published`, `failed` |
| `worker_process_duration_seconds` | histogram | `worker` | time on one message; **its rate is the busy ratio** |
| `worker_retries_total` | counter | `worker` | repeated attempts (max 3 per message) |
| `mailer_send_duration_seconds` | histogram | | one email send |
| `dlq_writes_total` | counter | `event_type` | rows written to `failed_jobs` |
| `poller_tick_duration_seconds` | histogram | `worker` | one poller tick |
| `poller_batch_entries` | histogram | `worker` | rows a tick picked up (pollers read at most 100) |
| `job_runs_total`, `job_duration_seconds` | counter, histogram | `task`, `result` / `task` | scheduled and cleanup tasks |
| `job_last_success_timestamp_seconds` | gauge | `task` | when the task last succeeded |
| `cleanup_deleted_rows_total` | counter | `task` | rows removed by cleanup |
| `worker_restarts_total`, `worker_panics_total` | counter | `worker` | restarts and recovered panics |

The label is `task`, not `job`: `job` is Prometheus's own scrape label and a clash would rename ours to `exported_job`.

### Backlog (read from Redis and Postgres at scrape time, cached 5 s, 2 s timeout)

`queue_length{queue}` (one Redis list per event type), `outbox_pending`, `outbox_oldest_pending_age_seconds`, `failed_jobs_unresolved`, `failed_jobs_oldest_age_seconds`, `booking_reminders_late` (reminders of confirmed bookings over 5 minutes overdue), `announcement_deliveries_pending`. A source that fails is left out and counted in `metrics_collect_errors_total{collector}` (and logged once a minute), never shown as 0.

### Business (read from Postgres, cached 60 s)

`business_bookings{status}`, `business_users{status}`, `business_courses{status}`, `business_articles{status}`, `business_consultation_slots_upcoming{status}`, `business_bookings_created_24h`, `business_users_registered_24h`. Upcoming slots are counted by the `SLOT_TIME_ZONE` wall clock.

### API

`http_requests_total{method,route,status}`, `http_request_duration_seconds{method,route}`, `http_requests_in_flight`. `route` is the mux pattern (`/v1/consultations/bookings/{id}`), never the raw path, so the label set stays small; unknown paths all land in `/`. Answers the mux itself gives (405) do not reach the middleware and are not counted.

### Support chat sockets (`api` process)

| Metric | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `support_ws_connections` | gauge | `audience` | open sockets: `user`, `staff` |
| `support_ws_commands_total` | counter | `audience`, `type`, `result` | commands from clients: `message`, `read`, `other`; `ok`, `rejected` (the client's fault) or `error` (the server's) |
| `support_ws_disconnects_total` | counter | `audience`, `reason` | how a socket ended: `client`, `unauthorized`, `token_expired`, `protocol`, `unavailable`, `too_many_connections`, `slow`, `ping_timeout`, `shutdown`, `internal` |
| `support_ws_publish_failures_total` | counter | — | events saved but not published to Redis, so not delivered live |
| `support_ws_relay_last_received_timestamp_seconds` | gauge | — | last delivery from Redis Pub/Sub to this replica; a heartbeat every 15 s keeps it fresh |

A connection refused before its first `auth` passes is not counted here; it shows in the API log. Dashboard *Support chat*; alerts `SupportDeliveryFailing`, `SupportRelaySilent`, `SupportSocketsDropped`, `SupportCommandErrors`, `SupportUnreadStale`.

### Resources (both processes, free)

`go_*` (heap, goroutines, GC, `go_gc_gomemlimit_bytes`), `process_*` (resident memory, CPU, descriptors), the database pool `db_*` (saturation is measured against `db_max_connections`) and the Redis pool `redis_pool_*`; containers from cAdvisor (`container_*`, memory, CPU, throttling, OOM kills).

## Deciding to scale

Each worker handles one message at a time and one worker runs per event type. Scaling means more replicas of the `worker` process (several consumers of one Redis list are safe, pollers use `FOR UPDATE SKIP LOCKED`). Signals, in order of usefulness:

1. **Busy ratio** `avg by (worker) (sum by (worker, instance) (rate(worker_process_duration_seconds_sum[5m])))`, the average over replicas: over 0.8 for ten minutes means the worker has no slack (alert `WorkerBusy`).
2. **Queue length** keeps growing (`queue_length`, alert `QueueBacklogGrowing`) while the busy ratio is high.
3. **Poller saturation**: a large share of ticks with a batch near the 100-row limit.
4. **p95 time per message** rising: look at `mailer_send_duration_seconds` to tell a slow SMTP server from a slow database.
5. **Memory**: `go_memstats_alloc_bytes / go_gc_gomemlimit_bytes` near 1 (alert `MemoryNearGoLimit`).

With several replicas Prometheus adds `instance`; use `sum by (worker)` for rates and `max` for the backlog gauges (every replica reports the same number). The scheduled tasks (digest, burst check, slot generation) are safe to run in several replicas but do the same work each.

## Alert rules

`infrastructure/prometheus/rules/learnflow.yml`: a process down, busy workers, a growing queue, a lagging outbox, late reminders, a growing or stale dead-letter queue, a worker panic, a stale scheduled task, memory near the limits, a saturated database pool, **Redis pool timeouts**, failing metric collection, API 5xx ratio and latency, support chat delivery, dropped sockets, command errors and a stale unread-email job. Dashboards and rules may use only metrics the code exports; `TestDashboardsUseOnlyExportedMetrics` and `TestAlertRulesUseOnlyExportedMetrics` enforce it.

## Alert delivery

Prometheus sends firing alerts to the Alertmanager (`infrastructure/alertmanager/alertmanager.yml`), which groups them by `alertname` and emails `oncall@learnflow.local`: critical ones are repeated hourly, the rest every 4 hours, and a "resolved" mail follows. Locally the mails land in **Mailpit** (`http://localhost:8025`), a mail catcher that sends nothing out. For a real SMTP server change the `global.smtp_*` settings (keep the password in `smtp_auth_password_file`, not in the file) and the `to` address. `make lint_prometheus` checks the Prometheus and Alertmanager configs.

## Lessons and limits

- **The Redis pool must exceed the number of workers.** Every worker holds a connection while it waits in `BLPop`, so the worker needs more than its 24 event-type consumers: with the shared `REDIS_POOL_SIZE=10` the new `redis_pool_timeouts_total` showed hundreds of timeouts and the backlog gauges failed. The dev compose sets `WORKER_REDIS_POOL_SIZE` (default 40) for the worker; set the same in production.
- **cAdvisor on Docker Desktop for macOS** reports only the root cgroup (no per-container `name`), so the container panels stay empty there; on a Linux host they work. The Go and process metrics do not depend on it.
- Time spent waiting in a queue is not measured (the messages carry no enqueue time); use `queue_length` and `outbox_oldest_pending_age_seconds`.
- Postgres and Redis server internals need `postgres_exporter` and `redis_exporter`, which are not wired up.

## Adding a metric

1. Define and register it in `internal/infrastructure/metrics` (labels from small fixed sets, never ids or emails; base units; `_total` for counters).
2. Record it from a worker or handler (not from services or repositories) through the nil-safe type.
3. Use it in a dashboard or rule only after step 1, the guard tests fail on unknown names.
4. Add a unit test with a fresh `prometheus.NewRegistry()` and `testutil.MetricValue`.
