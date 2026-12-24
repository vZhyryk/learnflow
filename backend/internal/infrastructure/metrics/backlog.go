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
// oldest due row (0 when none), and a reminder is late when a confirmed booking's reminder to an active recipient is over 5 minutes overdue.
const queryBacklog = `
	SELECT
		(SELECT count(*) FROM event_outbox WHERE status = 'pending'),
		COALESCE((SELECT extract(epoch FROM now() - min(available_at))::float8 FROM event_outbox WHERE status = 'pending' AND available_at <= now()), 0),
		(SELECT count(*) FROM failed_jobs WHERE resolved_at IS NULL),
		COALESCE((SELECT extract(epoch FROM now() - min(failed_at))::float8 FROM failed_jobs WHERE resolved_at IS NULL), 0),
		(SELECT count(*) FROM booking_reminders r JOIN consultation_bookings b ON b.id = r.booking_id AND b.status = 'confirmed'
			JOIN users ru ON ru.id = r.recipient_id AND ru.deleted_at IS NULL AND ru.status = 'active'
			WHERE r.status = 'pending' AND r.remind_at <= now() - interval '5 minutes' AND r.send_until > now()),
		(SELECT count(*) FROM announcement_email_deliveries d JOIN announcements a ON a.id = d.announcement_id
			WHERE d.status = 'pending' AND (a.expires_at IS NULL OR a.expires_at > now()))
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
	gauges  []backlogGauge
}

// backlogGauge is one table-backlog metric: its descriptor and how to read it from the stats.
type backlogGauge struct {
	desc  *prometheus.Desc
	value func(s backlogStats) float64
}

func newBacklogGauge(name, help string, value func(s backlogStats) float64) backlogGauge {
	return backlogGauge{desc: prometheus.NewDesc(name, help, nil, nil), value: value}
}

// NewBacklogCollector creates the collector and registers it, with its error counter, with reg.
func NewBacklogCollector(reg prometheus.Registerer, queues QueueSource, runner db.QueryRunner, queueNames []string, log *logger.Logger) *BacklogCollector {
	c := &BacklogCollector{
		queues:  queues,
		runner:  runner,
		names:   queueNames,
		fail:    newCollectFailures(reg, log),
		descLen: prometheus.NewDesc("queue_length", "Messages waiting in the Redis list of an event type.", []string{"queue"}, nil),
		gauges: []backlogGauge{
			newBacklogGauge("outbox_pending", "Pending rows of event_outbox.", func(s backlogStats) float64 { return float64(s.outboxPending) }),
			newBacklogGauge("outbox_oldest_pending_age_seconds", "Age of the oldest due pending outbox row.", func(s backlogStats) float64 { return s.outboxOldestAge }),
			newBacklogGauge("failed_jobs_unresolved", "Unresolved rows of the dead-letter queue.", func(s backlogStats) float64 { return float64(s.failedJobs) }),
			newBacklogGauge("failed_jobs_oldest_age_seconds", "Age of the oldest unresolved dead-letter queue row.", func(s backlogStats) float64 { return s.failedJobsOldestAge }),
			newBacklogGauge("booking_reminders_late", "Reminders of confirmed bookings overdue by more than 5 minutes.", func(s backlogStats) float64 { return float64(s.remindersLate) }),
			newBacklogGauge("announcement_deliveries_pending", "Pending announcement email deliveries.", func(s backlogStats) float64 { return float64(s.deliveriesPending) }),
		},
	}
	c.cache = newSnapshotCache(backlogTTL, c.load, func(s backlogSnapshot) bool { return s.statsOK && s.queuesOK })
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
	for _, g := range c.gauges {
		ch <- g.desc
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

	for _, g := range c.gauges {
		ch <- prometheus.MustNewConstMetric(g.desc, prometheus.GaugeValue, g.value(snap.stats))
	}
}
