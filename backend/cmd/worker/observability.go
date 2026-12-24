package main

import (
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/env"
	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/infrastructure/metrics"
	"learnflow_backend/internal/infrastructure/redis"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// defaultMetricsAddr is where the worker serves /metrics; WORKER_METRICS_ADDR overrides it.
const defaultMetricsAddr = ":9091"

// setupObservability registers the worker's metrics (workers, pools, queue backlog, business counts) with reg and starts
// the /metrics server for gatherer; the returned stop function shuts the server down.
func setupObservability(reg prometheus.Registerer, gatherer prometheus.Gatherer, dbInstance *pgxpool.Pool, redisClient *redis.Instance, log *logger.Logger) (workerMetrics *metrics.WorkerMetrics, stop func()) {
	metrics.RegisterDBMetrics(reg, dbInstance)
	metrics.RegisterRedisPoolMetrics(reg, redisClient.Raw())
	metrics.NewBacklogCollector(reg, metrics.RedisQueues{Client: redisClient.Raw()}, db.QueryRunner(dbInstance), queueNames(), log)
	metrics.NewBusinessCollector(reg, dbInstance, env.GetStringEnv("SLOT_TIME_ZONE", consultationsdomain.SlotTimeZone), log)

	stop = metrics.StartServer(env.GetStringEnv("WORKER_METRICS_ADDR", defaultMetricsAddr), gatherer, log)

	return metrics.NewWorkerMetrics(reg), stop
}

// queueNames lists the Redis lists the workers consume: one per event type.
func queueNames() []string {
	known := events.KnownEventTypes()
	names := make([]string, len(known))
	for i, eventType := range known {
		names[i] = string(eventType)
	}

	return names
}
