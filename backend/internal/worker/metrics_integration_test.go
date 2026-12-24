//go:build integration

package worker

import (
	"context"
	"testing"
	"time"

	"learnflow_backend/internal/shared/testutil"

	"github.com/prometheus/client_golang/prometheus"
	. "github.com/smartystreets/goconvey/convey"
)

func TestRunRecordsMetrics_Integration(t *testing.T) {
	Convey("Given an EmailWorker with metrics running against real Redis and Postgres", t, func() {
		eventType := uniqueEventType("run-metrics")
		w, _ := newRunIntegrationWorker(t, eventType, func(map[string]string) error { return nil })
		reg, m := newRegistry()
		AttachMetrics([]Worker{w}, m)

		payload := testPayload{Value: "msg-metrics"}
		t.Cleanup(func() { w.redisClient.Del(context.Background(), GenerateIdempotencyKey(eventType, payload)) })
		pushMessage(t, w, eventType, payload)
		pushMessage(t, w, eventType, payload)
		So(w.redisClient.LPush(context.Background(), eventType, "not-json").Err(), ShouldBeNil)

		cancel, done := startRun(t, w)

		Convey("A success, a duplicate and an invalid message are each counted once and timed", func() {
			So(waitForMetric(t, reg, "worker_process_duration_seconds", map[string]string{"worker": eventType}, 3), ShouldBeTrue)

			for result, want := range map[string]float64{"success": 1, "duplicate": 1, "invalid": 1} {
				got, _ := testutil.MetricValue(t, reg, "worker_messages_total", map[string]string{"worker": eventType, "result": result})
				So(got, ShouldEqual, want)
			}
			mails, _ := testutil.MetricValue(t, reg, "mailer_send_duration_seconds", nil)
			dlq, _ := testutil.MetricValue(t, reg, "dlq_writes_total", map[string]string{"event_type": eventType})
			So(mails, ShouldEqual, 1)
			So(dlq, ShouldEqual, 1)

			stopRunAndWait(t, cancel, done)
		})
	})
}

// waitForMetric polls until the series reaches want, or fails after 10 seconds.
func waitForMetric(t *testing.T, reg *prometheus.Registry, name string, labels map[string]string, want float64) bool {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if got, _ := testutil.MetricValue(t, reg, name, labels); got >= want {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}

	return false
}
