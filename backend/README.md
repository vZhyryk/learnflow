# Backend Structure

The backend is a Go modular monolith.

- `cmd/api` runs the HTTP API
- `cmd/worker` runs async consumers and background jobs
- `cmd/migrate` applies and rolls back database migrations
- `internal/<domain>` contains bounded contexts such as `auth`, `content`, `consultations`, and `support` (REST and WebSocket, see `../docs/adr/007-support-chat-transport.md`)
- `internal/infrastructure` holds infrastructure wiring like config, database, redis, metrics, and logging
- `internal/events` and `internal/worker` support event-driven flows
- `migrations` stores SQL migration files
- DB-backed tests are `*_integration_test.go` files next to the code (`make test_integration`)
