//go:build integration

package main

import (
	"testing"

	"learnflow_backend/internal/infrastructure/redis"
	"learnflow_backend/internal/shared/testutil"

	"github.com/prometheus/client_golang/prometheus"
	. "github.com/smartystreets/goconvey/convey"
)

func TestSetupObservability_Integration(t *testing.T) {
	Convey("Given a real database and Redis and the metrics server on a free port", t, func() {
		t.Setenv("WORKER_METRICS_ADDR", "127.0.0.1:0")
		pool := testutil.NewTestPool(t)
		redisInstance := redis.NewInstance(testutil.NewTestRedisClient(t))
		reg := prometheus.NewRegistry()

		workerMetrics, stop := setupObservability(reg, reg, pool, redisInstance, testutil.NewTestLogger())
		defer stop()

		Convey("Worker, pool, backlog and business metrics are all registered on the registry", func() {
			workerMetrics.InitWorker("w")
			names := testutil.MetricNames(t, reg)

			for _, name := range []string{"worker_panics_total", "db_total_connections", "redis_pool_total_connections", "queue_length", "outbox_pending", "business_bookings"} {
				So(names[name], ShouldBeTrue)
			}
		})
	})
}
