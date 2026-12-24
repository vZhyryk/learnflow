package metrics

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	. "github.com/smartystreets/goconvey/convey"
)

type fakeQueues struct {
	lengths map[string]int64
	err     error
	calls   int
}

func (f *fakeQueues) QueueLengths(_ context.Context, _ []string) (map[string]int64, error) {
	f.calls++

	return f.lengths, f.err
}

type backlogFixture struct {
	reg    *prometheus.Registry
	queues *fakeQueues
	dbErr  error
	dbRuns int
	c      *BacklogCollector
}

func newBacklogFixture() *backlogFixture {
	f := &backlogFixture{reg: prometheus.NewRegistry(), queues: &fakeQueues{lengths: map[string]int64{"a.event": 4, "b.event": 0}}}
	runner := &testutil.MockQueryRunner{QueryRowFn: func(context.Context, string, ...any) pgx.Row {
		f.dbRuns++

		return &testutil.MockRow{ScanFn: func(dest ...any) error {
			if f.dbErr != nil {
				return f.dbErr
			}
			*testutil.CastEnum[int64](dest[0], 0), *testutil.CastFloat64(dest[1], 1) = 3, 12.5
			*testutil.CastEnum[int64](dest[2], 2), *testutil.CastFloat64(dest[3], 3) = 2, 90
			*testutil.CastEnum[int64](dest[4], 4), *testutil.CastEnum[int64](dest[5], 5) = 1, 7

			return nil
		}}
	}}
	f.c = NewBacklogCollector(f.reg, f.queues, runner, []string{"a.event", "b.event"}, nil)

	return f
}

func TestBacklogCollector(t *testing.T) {
	Convey("Given a backlog collector with working sources", t, func() {
		f := newBacklogFixture()

		Convey("It exposes each queue length, including empty queues, and every table backlog", func() {
			a, _ := testutil.MetricValue(t, f.reg, "queue_length", map[string]string{"queue": "a.event"})
			b, seen := testutil.MetricValue(t, f.reg, "queue_length", map[string]string{"queue": "b.event"})
			So(a, ShouldEqual, 4)
			So(seen, ShouldBeTrue)
			So(b, ShouldEqual, 0)

			for name, want := range map[string]float64{
				"outbox_pending": 3, "outbox_oldest_pending_age_seconds": 12.5, "failed_jobs_unresolved": 2,
				"failed_jobs_oldest_age_seconds": 90, "booking_reminders_late": 1, "announcement_deliveries_pending": 7,
			} {
				got, ok := testutil.MetricValue(t, f.reg, name, nil)
				So(ok, ShouldBeTrue)
				So(got, ShouldEqual, want)
			}
		})

		Convey("Scrapes inside the TTL share one refresh, a later scrape refreshes again", func() {
			testutil.MetricValue(t, f.reg, "queue_length", nil)
			testutil.MetricValue(t, f.reg, "queue_length", nil)
			So(f.queues.calls, ShouldEqual, 1)
			So(f.dbRuns, ShouldEqual, 1)

			f.c.cache.now = func() time.Time { return time.Now().Add(backlogTTL + time.Second) }
			testutil.MetricValue(t, f.reg, "queue_length", nil)

			So(f.queues.calls, ShouldEqual, 2)
			So(f.dbRuns, ShouldEqual, 2)
		})
	})

	Convey("Given sources that fail", t, func() {
		f := newBacklogFixture()

		Convey("A failing Redis leaves the queue lengths out, keeps the table backlogs and counts the error", func() {
			f.queues.err = errors.New("redis down")

			_, hasQueues := testutil.MetricValue(t, f.reg, "queue_length", nil)
			_, hasOutbox := testutil.MetricValue(t, f.reg, "outbox_pending", nil)
			errs, _ := testutil.MetricValue(t, f.reg, "metrics_collect_errors_total", map[string]string{"collector": "backlog_redis"})

			So(hasQueues, ShouldBeFalse)
			So(hasOutbox, ShouldBeTrue)
			So(errs, ShouldEqual, 1)
		})

		Convey("A failing database leaves the table backlogs out, keeps the queue lengths and counts the error", func() {
			f.dbErr = testutil.ErrDBUnexpected

			_, hasQueues := testutil.MetricValue(t, f.reg, "queue_length", nil)
			_, hasOutbox := testutil.MetricValue(t, f.reg, "outbox_pending", nil)
			errs, _ := testutil.MetricValue(t, f.reg, "metrics_collect_errors_total", map[string]string{"collector": "backlog_db"})

			So(hasQueues, ShouldBeTrue)
			So(hasOutbox, ShouldBeFalse)
			So(errs, ShouldEqual, 1)
		})
	})
}

func TestRedisQueuesUnreachable(t *testing.T) {
	Convey("Given a Redis that cannot be reached", t, func() {
		_, err := RedisQueues{Client: testutil.UnreachableRedis()}.QueueLengths(context.Background(), []string{"a.event"})

		So(err, ShouldNotBeNil)
		So(err.Error(), ShouldContainSubstring, "metrics.QueueLengths")
	})
}

type businessRow struct {
	kind, status string
	n            int64
}

func businessRows(rows ...businessRow) *testutil.MockRows {
	mock := &testutil.MockRows{}
	for _, r := range rows {
		mock.Rows = append(mock.Rows, &testutil.MockRow{ScanFn: func(dest ...any) error {
			*testutil.CastStr(dest[0], 0), *testutil.CastStr(dest[1], 1), *testutil.CastEnum[int64](dest[2], 2) = r.kind, r.status, r.n

			return nil
		}})
	}

	return mock
}

func TestBusinessCollector(t *testing.T) {
	Convey("Given a business collector", t, func() {
		reg := prometheus.NewRegistry()
		var queryErr error
		runner := &testutil.MockQueryRunner{QueryFn: func(context.Context, string, ...any) (pgx.Rows, error) {
			if queryErr != nil {
				return nil, queryErr
			}

			return businessRows(
				businessRow{"bookings", "confirmed", 4}, businessRow{"bookings", "cancelled", 1},
				businessRow{"users", "active", 10}, businessRow{"slots_upcoming", "available", 25},
				businessRow{"bookings_created_24h", "", 3}, businessRow{"users_registered_24h", "", 2},
			), nil
		}}
		NewBusinessCollector(reg, runner, "Europe/Warsaw", nil)

		Convey("It exposes the counts by status, zero for statuses without rows, and the daily numbers", func() {
			confirmed, _ := testutil.MetricValue(t, reg, "business_bookings", map[string]string{"status": "confirmed"})
			noShow, seenNoShow := testutil.MetricValue(t, reg, "business_bookings", map[string]string{"status": "no_show"})
			active, _ := testutil.MetricValue(t, reg, "business_users", map[string]string{"status": "active"})
			free, _ := testutil.MetricValue(t, reg, "business_consultation_slots_upcoming", map[string]string{"status": "available"})
			published, seenCourses := testutil.MetricValue(t, reg, "business_courses", map[string]string{"status": "published"})
			booked24, _ := testutil.MetricValue(t, reg, "business_bookings_created_24h", nil)
			users24, _ := testutil.MetricValue(t, reg, "business_users_registered_24h", nil)

			So(confirmed, ShouldEqual, 4)
			So(seenNoShow, ShouldBeTrue)
			So(noShow, ShouldEqual, 0)
			So(active, ShouldEqual, 10)
			So(free, ShouldEqual, 25)
			So(seenCourses, ShouldBeTrue)
			So(published, ShouldEqual, 0)
			So(booked24, ShouldEqual, 3)
			So(users24, ShouldEqual, 2)
		})

		Convey("A failing query leaves the business metrics out and counts the error", func() {
			queryErr = testutil.ErrDBUnexpected

			names := testutil.MetricNames(t, reg)
			errs, _ := testutil.MetricValue(t, reg, "metrics_collect_errors_total", map[string]string{"collector": "business"})

			So(names["business_bookings"], ShouldBeFalse)
			So(errs, ShouldEqual, 1)
		})
	})
}

func TestRegisterRedisPoolMetrics(t *testing.T) {
	Convey("Given a Redis client", t, func() {
		reg := prometheus.NewRegistry()
		RegisterRedisPoolMetrics(reg, testutil.UnreachableRedis())

		Convey("The pool gauges and counters are exposed", func() {
			names := testutil.MetricNames(t, reg)

			for _, name := range []string{"redis_pool_total_connections", "redis_pool_idle_connections", "redis_pool_hits_total", "redis_pool_misses_total", "redis_pool_timeouts_total"} {
				So(names[name], ShouldBeTrue)
			}
		})
	})
}

func freeAddr(t *testing.T) string {
	t.Helper()

	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}

	return addr
}

// getMetrics fetches url and returns the status and body; an error means the server did not answer.
func getMetrics(url string) (status int, body string, err error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, http.NoBody)
	if err != nil {
		return 0, "", fmt.Errorf("new request: %w", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("do request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // a close failure on a test response changes nothing

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, "", fmt.Errorf("read body: %w", err)
	}

	return resp.StatusCode, string(data), nil
}

func TestStartServer(t *testing.T) {
	Convey("Given an address, a registry and a logger", t, func() {
		reg := prometheus.NewRegistry()
		NewWorkerMetrics(reg).ObserveMessage("w", ResultSuccess, time.Second)

		Convey("An empty address starts nothing and its stop function is harmless", func() {
			StartServer("", reg, testutil.NewTestLogger())()
		})

		Convey("The server answers GET /metrics with the registered metrics and stops on request", func() {
			addr := freeAddr(t)
			stop := StartServer(addr, reg, testutil.NewTestLogger())

			var body string
			So(retryUntil(func() bool {
				status, text, err := getMetrics("http://" + addr + "/metrics")
				body = text

				return err == nil && status == http.StatusOK
			}), ShouldBeTrue)
			So(strings.Contains(body, `worker_messages_total{result="success",worker="w"} 1`), ShouldBeTrue)

			stop()
			_, _, err := getMetrics("http://" + addr + "/metrics")
			So(err, ShouldNotBeNil)
		})
	})
}

func retryUntil(fn func() bool) bool {
	for i := 0; i < 50; i++ {
		if fn() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}

	return false
}

func TestCollectFailuresLogsOncePerInterval(t *testing.T) {
	Convey("Given a failure recorder with a logger", t, func() {
		reg := prometheus.NewRegistry()
		log, buf := testutil.NewBufferLogger(logger.LevelInfo)
		f := newCollectFailures(reg, log)

		Convey("Every failure is counted, but a collector logs only once per interval", func() {
			f.record("backlog_db", errors.New("connection refused"))
			f.record("backlog_db", errors.New("connection refused"))
			f.record("backlog_redis", errors.New("timeout"))

			counted, _ := testutil.MetricValue(t, reg, "metrics_collect_errors_total", map[string]string{"collector": "backlog_db"})
			So(counted, ShouldEqual, 2)
			So(strings.Count(buf.String(), "refresh failed"), ShouldEqual, 2)
			So(buf.String(), ShouldContainSubstring, "connection refused")
		})

		Convey("After the interval the same collector logs again", func() {
			f.record("backlog_db", errors.New("first"))
			f.logged["backlog_db"] = time.Now().Add(-failureLogInterval - time.Second)
			f.record("backlog_db", errors.New("second"))

			So(strings.Count(buf.String(), "refresh failed"), ShouldEqual, 2)
		})
	})
}
