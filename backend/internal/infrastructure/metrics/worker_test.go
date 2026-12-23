package metrics

import (
	"errors"
	"testing"
	"time"

	"learnflow_backend/internal/shared/testutil"

	"github.com/prometheus/client_golang/prometheus"
	. "github.com/smartystreets/goconvey/convey"
)

func TestWorkerMetrics(t *testing.T) {
	Convey("Given worker metrics on a fresh registry", t, func() {
		reg := prometheus.NewRegistry()
		m := NewWorkerMetrics(reg)

		Convey("A handled message counts by result and adds a duration observation", func() {
			m.ObserveMessage("email_a", ResultSuccess, 200*time.Millisecond)
			m.ObserveMessage("email_a", ResultSuccess, time.Second)
			m.ObserveMessage("email_a", ResultFailed, time.Second)

			success, _ := testutil.MetricValue(t, reg, "worker_messages_total", map[string]string{"worker": "email_a", "result": "success"})
			failed, _ := testutil.MetricValue(t, reg, "worker_messages_total", map[string]string{"worker": "email_a", "result": "failed"})
			observed, _ := testutil.MetricValue(t, reg, "worker_process_duration_seconds", map[string]string{"worker": "email_a"})
			So(success, ShouldEqual, 2)
			So(failed, ShouldEqual, 1)
			So(observed, ShouldEqual, 3)
		})

		Convey("Retries add only the attempts after the first, never a negative number", func() {
			m.AddRetries("email_a", 2)
			m.AddRetries("email_a", 0)
			m.AddRetries("email_a", -1)

			retries, _ := testutil.MetricValue(t, reg, "worker_retries_total", map[string]string{"worker": "email_a"})
			So(retries, ShouldEqual, 2)
		})

		Convey("A poller tick records its duration, its batch size and the published and failed rows", func() {
			m.ObserveTick("outbox_poller", 50*time.Millisecond, 10, 7)

			ticks, _ := testutil.MetricValue(t, reg, "poller_tick_duration_seconds", map[string]string{"worker": "outbox_poller"})
			batches, _ := testutil.MetricValue(t, reg, "poller_batch_entries", map[string]string{"worker": "outbox_poller"})
			published, _ := testutil.MetricValue(t, reg, "worker_messages_total", map[string]string{"worker": "outbox_poller", "result": "published"})
			failed, _ := testutil.MetricValue(t, reg, "worker_messages_total", map[string]string{"worker": "outbox_poller", "result": "failed"})
			So(ticks, ShouldEqual, 1)
			So(batches, ShouldEqual, 1)
			So(published, ShouldEqual, 7)
			So(failed, ShouldEqual, 3)
		})

		Convey("A job run counts by result, and only a successful one moves the last-success time", func() {
			m.ObserveJob("digest", time.Second, errors.New("boom"))
			_, seenAfterFailure := testutil.MetricValue(t, reg, "job_last_success_timestamp_seconds", map[string]string{"task": "digest"})

			m.ObserveJob("digest", time.Second, nil)
			lastSuccess, seenAfterSuccess := testutil.MetricValue(t, reg, "job_last_success_timestamp_seconds", map[string]string{"task": "digest"})
			ok, _ := testutil.MetricValue(t, reg, "job_runs_total", map[string]string{"task": "digest", "result": "success"})
			failed, _ := testutil.MetricValue(t, reg, "job_runs_total", map[string]string{"task": "digest", "result": "failed"})

			So(seenAfterFailure, ShouldBeFalse)
			So(seenAfterSuccess, ShouldBeTrue)
			So(lastSuccess, ShouldBeGreaterThan, float64(time.Now().Add(-time.Minute).Unix()))
			So(ok, ShouldEqual, 1)
			So(failed, ShouldEqual, 1)
		})

		Convey("Restarts, panics, dead-letter writes, mail sends and cleaned rows are counted", func() {
			m.WorkerRestarted("w")
			m.WorkerPanicked("w")
			m.DLQWrite("booking.user.created")
			m.ObserveMailerSend(time.Second)
			m.AddCleaned("outbox", 5)
			m.AddCleaned("outbox", 0)

			restarts, _ := testutil.MetricValue(t, reg, "worker_restarts_total", map[string]string{"worker": "w"})
			panics, _ := testutil.MetricValue(t, reg, "worker_panics_total", map[string]string{"worker": "w"})
			dlq, _ := testutil.MetricValue(t, reg, "dlq_writes_total", map[string]string{"event_type": "booking.user.created"})
			mails, _ := testutil.MetricValue(t, reg, "mailer_send_duration_seconds", nil)
			cleaned, _ := testutil.MetricValue(t, reg, "cleanup_deleted_rows_total", map[string]string{"task": "outbox"})
			So(restarts, ShouldEqual, 1)
			So(panics, ShouldEqual, 1)
			So(dlq, ShouldEqual, 1)
			So(mails, ShouldEqual, 1)
			So(cleaned, ShouldEqual, 5)
		})
	})
}

func TestWorkerMetricsNilReceiver(t *testing.T) {
	Convey("Given no metrics at all (a nil receiver)", t, func() {
		var m *WorkerMetrics

		Convey("Every method records nothing and does not panic", func() {
			// Nothing to assert beyond "this does not panic": workers built without metrics call these methods.
			m.ObserveMessage("w", ResultSuccess, time.Second)
			m.AddRetries("w", 2)
			m.DLQWrite("e")
			m.ObserveMailerSend(time.Second)
			m.ObserveTick("w", time.Second, 1, 1)
			m.WorkerRestarted("w")
			m.WorkerPanicked("w")
			m.ObserveJob("j", time.Second, nil)
			m.AddCleaned("j", 3)
		})
	})
}

func TestWorkerMetricsInitWorker(t *testing.T) {
	Convey("Given worker metrics", t, func() {
		reg := prometheus.NewRegistry()
		m := NewWorkerMetrics(reg)

		Convey("InitWorker creates the restart and panic series at zero", func() {
			m.InitWorker("w")

			restarts, restartsOK := testutil.MetricValue(t, reg, "worker_restarts_total", map[string]string{"worker": "w"})
			panics, panicsOK := testutil.MetricValue(t, reg, "worker_panics_total", map[string]string{"worker": "w"})
			So(restartsOK, ShouldBeTrue)
			So(panicsOK, ShouldBeTrue)
			So(restarts, ShouldEqual, 0)
			So(panics, ShouldEqual, 0)
		})
	})
}
