package metrics

import (
	"context"
	"errors"
	"fmt"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
)

const backlogTTL = 5 * time.Second

// QueueSource reads the lengths of the Redis lists the workers consume.
type QueueSource interface {
	QueueLengths(ctx context.Context, queues []string) (map[string]int64, error)
}

// RedisQueues reads list lengths with one pipelined LLEN per queue.
type RedisQueues struct {
	Client *redis.Client
}

// QueueLengths returns the length of every named list; a missing list has length 0.
func (r RedisQueues) QueueLengths(ctx context.Context, queues []string) (map[string]int64, error) {
	pipe := r.Client.Pipeline()
	cmds := make(map[string]*redis.IntCmd, len(queues))
	for _, q := range queues {
		cmds[q] = pipe.LLen(ctx, q)
	}

	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
		return nil, fmt.Errorf("metrics.QueueLengths: %w", err)
	}

	lengths := make(map[string]int64, len(queues))
	for q, cmd := range cmds {
		lengths[q] = cmd.Val()
	}

	return lengths, nil
}

// queryBacklog counts the work waiting in the tables behind the pollers and the dead-letter queue. The age is that of the
// oldest due row (0 when none), and a reminder is late when a confirmed booking's reminder is over 5 minutes overdue.
const queryBacklog = `
	SELECT
		(SELECT count(*) FROM event_outbox WHERE status = 'pending'),
		COALESCE((SELECT extract(epoch FROM now() - min(available_at))::float8 FROM event_outbox WHERE status = 'pending' AND available_at <= now()), 0),
		(SELECT count(*) FROM failed_jobs WHERE resolved_at IS NULL),
		COALESCE((SELECT extract(epoch FROM now() - min(failed_at))::float8 FROM failed_jobs WHERE resolved_at IS NULL), 0),
		(SELECT count(*) FROM booking_reminders r JOIN consultation_bookings b ON b.id = r.booking_id AND b.status = 'confirmed'
			WHERE r.status = 'pending' AND r.remind_at <= now() - interval '5 minutes' AND r.send_until > now()),
		(SELECT count(*) FROM announcement_email_deliveries WHERE status = 'pending')
`

type backlogStats struct {
	outboxPending, failedJobs, remindersLate, deliveriesPending int64
	outboxOldestAge, failedJobsOldestAge                        float64
}

type backlogSnapshot struct {
	queues   map[string]int64
	stats    backlogStats
	statsOK  bool
	queuesOK bool
}

// BacklogCollector exposes the queue lengths and the table backlogs at scrape time, cached for a few seconds. A source
// that fails is left out of the scrape and counted in metrics_collect_errors_total instead of being reported as zero.
type BacklogCollector struct {
	queues  QueueSource
	runner  db.QueryRunner
	names   []string
	fail    *collectFailures
	cache   *snapshotCache[backlogSnapshot]
	descLen *prometheus.Desc
	descs   map[string]*prometheus.Desc
}

// NewBacklogCollector creates the collector and registers it, with its error counter, with reg.
func NewBacklogCollector(reg prometheus.Registerer, queues QueueSource, runner db.QueryRunner, queueNames []string, log *logger.Logger) *BacklogCollector {
	c := &BacklogCollector{
		queues: queues, runner: runner, names: queueNames,
		fail:    newCollectFailures(reg, log),
		descLen: prometheus.NewDesc("queue_length", "Messages waiting in the Redis list of an event type.", []string{"queue"}, nil),
		descs: map[string]*prometheus.Desc{
			"outbox_pending":                    prometheus.NewDesc("outbox_pending", "Pending rows of event_outbox.", nil, nil),
			"outbox_oldest_pending_age_seconds": prometheus.NewDesc("outbox_oldest_pending_age_seconds", "Age of the oldest due pending outbox row.", nil, nil),
			"failed_jobs_unresolved":            prometheus.NewDesc("failed_jobs_unresolved", "Unresolved rows of the dead-letter queue.", nil, nil),
			"failed_jobs_oldest_age_seconds":    prometheus.NewDesc("failed_jobs_oldest_age_seconds", "Age of the oldest unresolved dead-letter queue row.", nil, nil),
			"booking_reminders_late":            prometheus.NewDesc("booking_reminders_late", "Reminders of confirmed bookings overdue by more than 5 minutes.", nil, nil),
			"announcement_deliveries_pending":   prometheus.NewDesc("announcement_deliveries_pending", "Pending announcement email deliveries.", nil, nil),
		},
	}
	c.cache = newSnapshotCache(backlogTTL, c.load)
	reg.MustRegister(c)

	return c
}

func (c *BacklogCollector) load(ctx context.Context) backlogSnapshot {
	var snap backlogSnapshot

	lengths, err := c.queues.QueueLengths(ctx, c.names)
	if err != nil {
		c.fail.record("backlog_redis", err)
	} else {
		snap.queues, snap.queuesOK = lengths, true
	}

	s := &snap.stats
	err = c.runner.QueryRow(ctx, queryBacklog).Scan(&s.outboxPending, &s.outboxOldestAge, &s.failedJobs, &s.failedJobsOldestAge, &s.remindersLate, &s.deliveriesPending)
	if err != nil {
		c.fail.record("backlog_db", err)
	} else {
		snap.statsOK = true
	}

	return snap
}

// Describe sends the descriptors of the metrics this collector exposes.
func (c *BacklogCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.descLen
	for _, d := range c.descs {
		ch <- d
	}
}

// Collect sends the cached snapshot, refreshing it first when it is older than the TTL.
func (c *BacklogCollector) Collect(ch chan<- prometheus.Metric) {
	snap := c.cache.get()

	if snap.queuesOK {
		for _, q := range c.names {
			ch <- prometheus.MustNewConstMetric(c.descLen, prometheus.GaugeValue, float64(snap.queues[q]), q)
		}
	}
	if !snap.statsOK {
		return
	}

	s := snap.stats
	for name, value := range map[string]float64{
		"outbox_pending":                    float64(s.outboxPending),
		"outbox_oldest_pending_age_seconds": s.outboxOldestAge,
		"failed_jobs_unresolved":            float64(s.failedJobs),
		"failed_jobs_oldest_age_seconds":    s.failedJobsOldestAge,
		"booking_reminders_late":            float64(s.remindersLate),
		"announcement_deliveries_pending":   float64(s.deliveriesPending),
	} {
		ch <- prometheus.MustNewConstMetric(c.descs[name], prometheus.GaugeValue, value)
	}
}
