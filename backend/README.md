# Backend Structure

The backend is a Go modular monolith.

- `cmd/api` runs the HTTP API
- `cmd/worker` runs async consumers and background jobs
- `cmd/migrate` is reserved for database migrations and seed logic
- `internal/<domain>` contains bounded contexts such as `auth`, `content`, and `consultations`
- `internal/infrastructure` holds infrastructure wiring like config, database, redis, metrics, and logging
- `internal/events` and `internal/worker` support event-driven flows
- `migrations` stores SQL migration files
- DB-backed tests are `*_integration_test.go` files next to the code (`make test_integration`)
