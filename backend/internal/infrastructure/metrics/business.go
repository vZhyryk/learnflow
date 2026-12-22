package metrics

import (
	"context"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const businessTTL = time.Minute

// queryBusiness counts the business entities by status and the last day's new bookings and users, in one round trip.
const queryBusiness = `
	SELECT 'bookings' AS kind, status, count(*) FROM consultation_bookings GROUP BY status
	UNION ALL SELECT 'users', status, count(*) FROM users WHERE deleted_at IS NULL GROUP BY status
	UNION ALL SELECT 'courses', status, count(*) FROM courses WHERE deleted_at IS NULL GROUP BY status
	UNION ALL SELECT 'articles', status, count(*) FROM articles WHERE deleted_at IS NULL GROUP BY status
	UNION ALL SELECT 'slots_upcoming', status, count(*) FROM consultation_slots WHERE date >= current_date GROUP BY status
	UNION ALL SELECT 'bookings_created_24h', '', count(*) FROM consultation_bookings WHERE created_at > now() - interval '24 hours'
	UNION ALL SELECT 'users_registered_24h', '', count(*) FROM users WHERE created_at > now() - interval '24 hours'
`

// businessStatuses are reported as 0 when no row has them, so a dashboard sees a steady set of series.
var businessStatuses = map[string][]string{
	"bookings":       {"created", "confirmed", "cancelled", "completed", "no_show"},
	"users":          {"pending_verification", "active", "blocked", "deleted"},
	"courses":        {"draft", "published", "archived"},
	"articles":       {"draft", "published", "archived"},
	"slots_upcoming": {"available", "booked", "blocked"},
}

type businessSnapshot struct {
	counts map[string]map[string]int64
	ok     bool
}

// BusinessCollector exposes entity counts by status and the last day's activity at scrape time, cached for a minute.
type BusinessCollector struct {
	runner db.QueryRunner
	fail   *collectFailures
	cache  *snapshotCache[businessSnapshot]
	byKind map[string]*prometheus.Desc
	daily  map[string]*prometheus.Desc
}

// NewBusinessCollector creates the collector and registers it, with its error counter, with reg.
func NewBusinessCollector(reg prometheus.Registerer, runner db.QueryRunner, log *logger.Logger) *BusinessCollector {
	status := []string{"status"}
	c := &BusinessCollector{
		runner: runner, fail: newCollectFailures(reg, log),
		byKind: map[string]*prometheus.Desc{
			"bookings":       prometheus.NewDesc("business_bookings", "Consultation bookings by status.", status, nil),
			"users":          prometheus.NewDesc("business_users", "Users by status, soft-deleted ones excluded.", status, nil),
			"courses":        prometheus.NewDesc("business_courses", "Courses by status, soft-deleted ones excluded.", status, nil),
			"articles":       prometheus.NewDesc("business_articles", "Articles by status, soft-deleted ones excluded.", status, nil),
			"slots_upcoming": prometheus.NewDesc("business_consultation_slots_upcoming", "Consultation slots from today on, by status.", status, nil),
		},
		daily: map[string]*prometheus.Desc{
			"bookings_created_24h": prometheus.NewDesc("business_bookings_created_24h", "Bookings created in the last 24 hours.", nil, nil),
			"users_registered_24h": prometheus.NewDesc("business_users_registered_24h", "Users registered in the last 24 hours.", nil, nil),
		},
	}
	c.cache = newSnapshotCache(businessTTL, c.load)
	reg.MustRegister(c)

	return c
}

func (c *BusinessCollector) load(ctx context.Context) businessSnapshot {
	rows, err := c.runner.Query(ctx, queryBusiness)
	if err != nil {
		c.fail.record("business", err)
		return businessSnapshot{}
	}
	defer rows.Close()

	counts := map[string]map[string]int64{}
	for rows.Next() {
		var kind, status string
		var n int64
		if err = rows.Scan(&kind, &status, &n); err != nil {
			c.fail.record("business", err)
			return businessSnapshot{}
		}
		if counts[kind] == nil {
			counts[kind] = map[string]int64{}
		}
		counts[kind][status] = n
	}
	if err = rows.Err(); err != nil {
		c.fail.record("business", err)
		return businessSnapshot{}
	}

	return businessSnapshot{counts: counts, ok: true}
}

// Describe sends the descriptors of the metrics this collector exposes.
func (c *BusinessCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range c.byKind {
		ch <- d
	}
	for _, d := range c.daily {
		ch <- d
	}
}

// Collect sends the cached snapshot, refreshing it first when it is older than the TTL.
func (c *BusinessCollector) Collect(ch chan<- prometheus.Metric) {
	snap := c.cache.get()
	if !snap.ok {
		return
	}

	for kind, desc := range c.byKind {
		byStatus := map[string]int64{}
		for _, s := range businessStatuses[kind] {
			byStatus[s] = 0
		}
		for s, n := range snap.counts[kind] {
			byStatus[s] = n
		}
		for s, n := range byStatus {
			ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, float64(n), s)
		}
	}
	for kind, desc := range c.daily {
		ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, float64(snap.counts[kind][""]))
	}
}
