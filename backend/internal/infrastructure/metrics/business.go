package metrics

import (
	"context"
	"fmt"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const businessTTL = time.Minute

// Kinds of business counts: the first column of queryBusiness and the key of the descriptors below. The daily counts have
// no status (noStatus).
const (
	kindBookings           = "bookings"
	kindUsers              = "users"
	kindCourses            = "courses"
	kindArticles           = "articles"
	kindSlotsUpcoming      = "slots_upcoming"
	kindBookingsCreated24h = "bookings_created_24h"
	kindUsersRegistered24h = "users_registered_24h"

	noStatus = ""
)

// queryBusiness counts the business entities by status and the last day's new bookings and users, in one round trip.
var queryBusiness = fmt.Sprintf(`
	SELECT '%s' AS kind, status, count(*) FROM consultation_bookings GROUP BY status
	UNION ALL SELECT '%s', status, count(*) FROM users WHERE deleted_at IS NULL GROUP BY status
	UNION ALL SELECT '%s', status, count(*) FROM courses WHERE deleted_at IS NULL GROUP BY status
	UNION ALL SELECT '%s', status, count(*) FROM articles WHERE deleted_at IS NULL GROUP BY status
	UNION ALL SELECT '%s', status, count(*) FROM consultation_slots WHERE (date + start_time) AT TIME ZONE $1 >= now() GROUP BY status
	UNION ALL SELECT '%s', '%s', count(*) FROM consultation_bookings WHERE created_at > now() - interval '24 hours'
	UNION ALL SELECT '%s', '%s', count(*) FROM users WHERE created_at > now() - interval '24 hours'
`, kindBookings, kindUsers, kindCourses, kindArticles, kindSlotsUpcoming,
	kindBookingsCreated24h, noStatus, kindUsersRegistered24h, noStatus)

// businessStatuses are reported as 0 when no row has them, so a dashboard sees a steady set of series.
var businessStatuses = map[string][]string{
	kindBookings:      {"created", "confirmed", "cancelled", "completed", "no_show"},
	kindUsers:         {"pending_verification", "active", "blocked", "deleted"},
	kindCourses:       {"draft", "published", "archived"},
	kindArticles:      {"draft", "published", "archived"},
	kindSlotsUpcoming: {"available", "booked", "blocked"},
}

type businessSnapshot struct {
	counts map[string]map[string]int64
	ok     bool
}

// BusinessCollector exposes entity counts by status and the last day's activity at scrape time, cached for a minute.
type BusinessCollector struct {
	runner       db.QueryRunner
	slotTimeZone string
	fail         *collectFailures
	cache        *snapshotCache[businessSnapshot]
	byKind       map[string]*prometheus.Desc
	daily        map[string]*prometheus.Desc
}

// NewBusinessCollector creates the collector and registers it, with its error counter, with reg; slotTimeZone is the
// zone the slot schedule is written in.
func NewBusinessCollector(reg prometheus.Registerer, runner db.QueryRunner, slotTimeZone string, log *logger.Logger) *BusinessCollector {
	status := []string{"status"}
	c := &BusinessCollector{
		runner: runner, slotTimeZone: slotTimeZone, fail: newCollectFailures(reg, log),
		byKind: map[string]*prometheus.Desc{
			kindBookings:      prometheus.NewDesc("business_bookings", "Consultation bookings by status.", status, nil),
			kindUsers:         prometheus.NewDesc("business_users", "Users by status, soft-deleted ones excluded.", status, nil),
			kindCourses:       prometheus.NewDesc("business_courses", "Courses by status, soft-deleted ones excluded.", status, nil),
			kindArticles:      prometheus.NewDesc("business_articles", "Articles by status, soft-deleted ones excluded.", status, nil),
			kindSlotsUpcoming: prometheus.NewDesc("business_consultation_slots_upcoming", "Consultation slots that have not started yet, by status.", status, nil),
		},
		daily: map[string]*prometheus.Desc{
			kindBookingsCreated24h: prometheus.NewDesc("business_bookings_created_24h", "Bookings created in the last 24 hours.", nil, nil),
			kindUsersRegistered24h: prometheus.NewDesc("business_users_registered_24h", "Users registered in the last 24 hours.", nil, nil),
		},
	}
	c.cache = newSnapshotCache(businessTTL, c.load, func(s businessSnapshot) bool { return s.ok })
	reg.MustRegister(c)

	return c
}

func (c *BusinessCollector) load(ctx context.Context) businessSnapshot {
	rows, err := c.runner.Query(ctx, queryBusiness, c.slotTimeZone)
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
		ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, float64(snap.counts[kind][noStatus]))
	}
}
