# syntax=docker/dockerfile:1.7

FROM golang:1.26-alpine AS base

WORKDIR /app

RUN apk add --no-cache git

COPY go.mod go.sum ./
RUN go mod download

FROM base AS dev

RUN go install github.com/air-verse/air@v1.65.3

COPY . .

EXPOSE 8080

CMD ["air", "-c", ".air.toml"]

FROM base AS builder

COPY . .

## Runtime binaries
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -buildvcs=false -o /out/api ./cmd/api
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -buildvcs=false -o /out/worker ./cmd/worker
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -buildvcs=false -o /out/migrate ./cmd/migrate

## API runtime
FROM alpine:3.23.3 AS api
RUN apk add --no-cache ca-certificates \
    && addgroup -g 1000 app \
    && adduser -D -u 1000 -G app app
WORKDIR /app
COPY --from=builder /out/api /app/api
RUN chown app:app /app/api
USER app:app
# Soft memory limit for the Go GC — keep in sync with the container's memory
# limit set by the orchestrator (e.g. Docker/K8s `resources.limits.memory`).
ENV GOMEMLIMIT=450MiB
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget --no-verbose --tries=1 --spider http://localhost:${PORT:-8080}/health || exit 1
CMD ["/app/api"]

## Worker runtime
FROM alpine:3.23.3 AS worker
RUN apk add --no-cache ca-certificates \
    && addgroup -g 1000 app \
    && adduser -D -u 1000 -G app app
WORKDIR /app
COPY --from=builder /out/worker /app/worker
RUN chown app:app /app/worker
USER app:app
# Soft memory limit for the Go GC — keep in sync with the container's memory
# limit set by the orchestrator (e.g. Docker/K8s `resources.limits.memory`).
ENV GOMEMLIMIT=450MiB
# Prometheus scrapes /metrics here (WORKER_METRICS_ADDR); keep the port off the public network.
EXPOSE 9091
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD pgrep -f /app/worker || exit 1
CMD ["/app/worker"]

## Migration runtime
FROM alpine:3.23.3 AS migrate
RUN apk add --no-cache ca-certificates \
    && addgroup -g 1000 app \
    && adduser -D -u 1000 -G app app
WORKDIR /app
COPY --from=builder /out/migrate /app/migrate
COPY migrations /app/migrations
RUN chown -R app:app /app
USER app:app
# Soft memory limit for the Go GC — keep in sync with the container's memory
# limit set by the orchestrator (e.g. Docker/K8s `resources.limits.memory`).
ENV GOMEMLIMIT=450MiB
CMD ["/app/migrate", "-direction", "up"]
