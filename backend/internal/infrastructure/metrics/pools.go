package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
)

// RegisterRedisPoolMetrics registers gauges and counters for the Redis client's connection pool with reg.
func RegisterRedisPoolMetrics(reg prometheus.Registerer, client *redis.Client) {
	stat := func() *redis.PoolStats { return client.PoolStats() }

	reg.MustRegister(
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "redis_pool_total_connections", Help: "Connections in the Redis pool.",
		}, func() float64 { return float64(stat().TotalConns) }),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "redis_pool_idle_connections", Help: "Idle connections in the Redis pool.",
		}, func() float64 { return float64(stat().IdleConns) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{
			Name: "redis_pool_hits_total", Help: "Times a free pooled connection was found.",
		}, func() float64 { return float64(stat().Hits) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{
			Name: "redis_pool_misses_total", Help: "Times no free pooled connection was found.",
		}, func() float64 { return float64(stat().Misses) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{
			Name: "redis_pool_timeouts_total", Help: "Times waiting for a pooled connection timed out.",
		}, func() float64 { return float64(stat().Timeouts) }),
	)
}
