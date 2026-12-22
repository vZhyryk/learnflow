package worker

import (
	"context"
	"errors"
	"testing"
	"time"

	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/metrics"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/prometheus/client_golang/prometheus"
	. "github.com/smartystreets/goconvey/convey"
)

func newRegistry() (*prometheus.Registry, *metrics.WorkerMetrics) {
	reg := prometheus.NewRegistry()

	return reg, metrics.NewWorkerMetrics(reg)
}

func TestMessageErrorResult(t *testing.T) {
	Convey("Given the errors that stop a message being taken up", t, func() {
		So(messageErrorResult(errAlreadyProcessed), ShouldEqual, metrics.ResultDuplicate)
		So(messageErrorResult(errNotEmailAnnouncement), ShouldEqual, metrics.ResultSkipped)
		So(messageErrorResult(invalidPayloadError{errors.New("bad json")}), ShouldEqual, metrics.ResultInvalid)
		So(messageErrorResult(testutil.ErrRedisUnavailable), ShouldEqual, metrics.ResultRejected)
	})
}

func TestEmailWorkerResultsAndMetrics(t *testing.T) {
	Convey("Given an EmailWorker with metrics on a fresh registry", t, func() {
		f := newNotificationFixture()
		reg, m := newRegistry()
		AttachMetrics([]Worker{f.w}, m)
		payload := testPayload{Value: "user-1"}
		name := map[string]string{"worker": "test_event"}

		Convey("A sent email is a success and its mail send is timed", func() {
			result := f.w.processAndHandleFailure(context.Background(), &payload, "key")

			mails, _ := testutil.MetricValue(t, reg, "mailer_send_duration_seconds", nil)
			_, hasRetries := testutil.MetricValue(t, reg, "worker_retries_total", name)
			So(result, ShouldEqual, metrics.ResultSuccess)
			So(mails, ShouldEqual, 1)
			So(hasRetries, ShouldBeFalse)
		})

		Convey("An opted-out recipient is skipped and nothing is sent", func() {
			f.optedIn = false

			result := f.w.processAndHandleFailure(context.Background(), &payload, "key")

			mails, _ := testutil.MetricValue(t, reg, "mailer_send_duration_seconds", nil)
			So(result, ShouldEqual, metrics.ResultSkipped)
			So(mails, ShouldEqual, 0)
		})

		Convey("A send that keeps failing ends as failed with its dead-letter write counted", func() {
			f.sendErr = testutil.ErrDBUnexpected
			ctx, cancel := context.WithCancel(context.Background())
			cancel() // a cancelled ctx stops retry.Do after the first attempt instead of waiting out the backoff

			result := f.w.processAndHandleFailure(ctx, &payload, "key")

			dlq, _ := testutil.MetricValue(t, reg, "dlq_writes_total", map[string]string{"event_type": "test.event"})
			So(result, ShouldEqual, metrics.ResultFailed)
			So(dlq, ShouldEqual, 1)
		})

		Convey("Preferences that cannot be read end as failed", func() {
			f.prefsErr = testutil.ErrDBUnexpected

			So(f.w.processAndHandleFailure(context.Background(), &payload, "key"), ShouldEqual, metrics.ResultFailed)
		})
	})

	Convey("Given an EmailWorker without metrics", t, func() {
		f := newNotificationFixture()

		Convey("It works the same and records nothing", func() {
			So(f.w.processAndHandleFailure(context.Background(), &testPayload{Value: "user-1"}, "key"), ShouldEqual, metrics.ResultSuccess)
		})
	})
}

func TestAttachMetricsNamesTheWorkers(t *testing.T) {
	Convey("Given workers of every kind", t, func() {
		_, m := newRegistry()
		runner := &testutil.MockQueryRunner{}
		email := newTestEmailWorker()
		poller := newTestPoller(runner, nil, time.Hour)
		cleanup := newTestOutboxCleanupWorker(runner)
		scheduled := NewScheduledWorker[GenerateSlots](testutil.NewTestLogger(), time.Hour, "GenerateSlots", func(context.Context) error { return nil })
		fanOut := newTestAnnouncementFanOutWorker(runner, testutil.UnreachableRedis(), nil, nil)
		workers := []Worker{email, poller, cleanup, scheduled, fanOut}

		AttachMetrics(workers, m)

		Convey("Each worker records them and is labelled by its own name", func() {
			So(email.metrics, ShouldEqual, m)
			So(poller.metrics, ShouldEqual, m)
			So(cleanup.metrics, ShouldEqual, m)
			So(scheduled.metrics, ShouldEqual, m)
			So(fanOut.metrics, ShouldEqual, m)
			So(fanOut.dlq.metrics, ShouldEqual, m)

			So(workerLabel(email), ShouldEqual, "test_event")
			So(workerLabel(poller), ShouldEqual, "testPoller")
			So(workerLabel(cleanup), ShouldEqual, "OutboxCleanupWorker")
			So(workerLabel(scheduled), ShouldEqual, "GenerateSlots")
			So(workerLabel(fanOut), ShouldEqual, "announcement_fanout")
		})

		Convey("A worker with no name is labelled by its type", func() {
			So(workerLabel(&ctxAwareWorker{}), ShouldEqual, "*worker.ctxAwareWorker")
		})

		Convey("A worker that records no metrics is left alone", func() {
			// Nothing to assert beyond "this does not panic": such a worker does not implement metricsAttacher.
			AttachMetrics([]Worker{&ctxAwareWorker{}}, m)
		})
	})
}

func TestPollerTickMetrics(t *testing.T) {
	Convey("Given a Poller with metrics", t, func() {
		reg, m := newRegistry()
		published := 0
		entries := []PollerEntry[OutboxPoller]{
			{ID: "1", EventType: events.EventUserRegistered, PayloadJSON: `{}`},
			{ID: "2", EventType: events.EventUserBlocked, PayloadJSON: `{}`},
			{ID: "3", EventType: events.EventUserDeleted, PayloadJSON: `{}`},
		}
		runner := &testutil.MockQueryRunner{
			QueryFn: func(context.Context, string, ...any) (pgx.Rows, error) {
				rows := &testutil.MockRows{}
				for _, e := range entries {
					rows.Rows = append(rows.Rows, &testutil.MockRow{ScanFn: fakeOutboxEntryScan(e)})
				}
				return rows, nil
			},
			ExecFn: func(context.Context, string, ...any) (pgconn.CommandTag, error) {
				return pgconn.NewCommandTag("UPDATE 2"), nil
			},
		}
		p := newTestPoller(runner, &mockPublisher{publish: func(_ context.Context, eventType events.EventType, _ any) error {
			if eventType == events.EventUserDeleted {
				return testutil.ErrRedisUnavailable
			}
			published++
			return nil
		}}, time.Hour)
		AttachMetrics([]Worker{p}, m)

		Convey("A tick records its duration, the rows picked up and how many were published or failed", func() {
			p.poll(context.Background())

			label := map[string]string{"worker": "testPoller"}
			ticks, _ := testutil.MetricValue(t, reg, "poller_tick_duration_seconds", label)
			batches, _ := testutil.MetricValue(t, reg, "poller_batch_entries", label)
			ok, _ := testutil.MetricValue(t, reg, "worker_messages_total", map[string]string{"worker": "testPoller", "result": "published"})
			failed, _ := testutil.MetricValue(t, reg, "worker_messages_total", map[string]string{"worker": "testPoller", "result": "failed"})
			So(ticks, ShouldEqual, 1)
			So(batches, ShouldEqual, 1)
			So(ok, ShouldEqual, 2)
			So(failed, ShouldEqual, 1)
		})
	})

	Convey("Given a Poller whose query fails", t, func() {
		reg, m := newRegistry()
		p := newTestPoller(&testutil.MockQueryRunner{QueryFn: testutil.AlwaysFailsQuery}, nil, time.Hour)
		AttachMetrics([]Worker{p}, m)

		Convey("The tick is still timed, with an empty batch", func() {
			p.poll(context.Background())

			ticks, _ := testutil.MetricValue(t, reg, "poller_tick_duration_seconds", map[string]string{"worker": "testPoller"})
			_, hasPublished := testutil.MetricValue(t, reg, "worker_messages_total", map[string]string{"worker": "testPoller", "result": "published"})
			So(ticks, ShouldEqual, 1)
			So(hasPublished, ShouldBeTrue)
		})
	})
}

func TestCleanupAndScheduledJobMetrics(t *testing.T) {
	Convey("Given a CleanupWorker with metrics", t, func() {
		reg, m := newRegistry()
		batches := []string{"DELETE 1000", "DELETE 40"}
		calls := 0
		runner := &testutil.MockQueryRunner{ExecFn: func(context.Context, string, ...any) (pgconn.CommandTag, error) {
			tag := pgconn.NewCommandTag(batches[calls])
			calls++
			return tag, nil
		}}
		w := newTestOutboxCleanupWorker(runner)
		AttachMetrics([]Worker{w}, m)
		job := map[string]string{"task": "OutboxCleanupWorker"}

		Convey("A run counts the rows deleted over all its batches and marks the job successful", func() {
			w.poll(context.Background())

			deleted, _ := testutil.MetricValue(t, reg, "cleanup_deleted_rows_total", map[string]string{"task": "OutboxCleanupWorker"})
			ok, _ := testutil.MetricValue(t, reg, "job_runs_total", map[string]string{"task": "OutboxCleanupWorker", "result": "success"})
			_, hasLastSuccess := testutil.MetricValue(t, reg, "job_last_success_timestamp_seconds", job)
			So(deleted, ShouldEqual, 1040)
			So(ok, ShouldEqual, 1)
			So(hasLastSuccess, ShouldBeTrue)
		})

		Convey("A shutdown during the run records nothing", func() {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()

			w.poll(ctx)

			_, seen := testutil.MetricValue(t, reg, "job_runs_total", map[string]string{"task": "OutboxCleanupWorker", "result": "success"})
			So(seen, ShouldBeFalse)
		})
	})

	Convey("Given a failing CleanupWorker", t, func() {
		reg, m := newRegistry()
		w := newTestOutboxCleanupWorker(&testutil.MockQueryRunner{ExecFn: testutil.AlwaysFailsExec})
		AttachMetrics([]Worker{w}, m)

		Convey("The run is counted as failed and does not move the last-success time", func() {
			w.poll(context.Background())

			failed, _ := testutil.MetricValue(t, reg, "job_runs_total", map[string]string{"task": "OutboxCleanupWorker", "result": "failed"})
			_, hasLastSuccess := testutil.MetricValue(t, reg, "job_last_success_timestamp_seconds", map[string]string{"task": "OutboxCleanupWorker"})
			So(failed, ShouldEqual, 1)
			So(hasLastSuccess, ShouldBeFalse)
		})
	})

	Convey("Given a ScheduledWorker with metrics", t, func() {
		reg, m := newRegistry()
		var runErr error
		w := NewScheduledWorker[GenerateSlots](testutil.NewTestLogger(), time.Hour, "GenerateSlots", func(context.Context) error { return runErr })
		AttachMetrics([]Worker{w}, m)

		Convey("A successful run and a failed run are counted apart", func() {
			w.runOnce(context.Background())
			runErr = testutil.ErrDBUnexpected
			w.runOnce(context.Background())

			ok, _ := testutil.MetricValue(t, reg, "job_runs_total", map[string]string{"task": "GenerateSlots", "result": "success"})
			failed, _ := testutil.MetricValue(t, reg, "job_runs_total", map[string]string{"task": "GenerateSlots", "result": "failed"})
			So(ok, ShouldEqual, 1)
			So(failed, ShouldEqual, 1)
		})

		Convey("A run cut short by shutdown is not counted", func() {
			runErr = context.Canceled

			w.runOnce(context.Background())

			_, seen := testutil.MetricValue(t, reg, "job_runs_total", map[string]string{"task": "GenerateSlots", "result": "failed"})
			So(seen, ShouldBeFalse)
		})
	})
}

func TestRunSupervisedCountsPanicsAndRestarts(t *testing.T) {
	Convey("Given a worker that panics once, then blocks", t, func() {
		reg, m := newRegistry()
		w := &panicNTimesWorker{n: 1, calledCh: make(chan int32, 3)}
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)

		done := make(chan struct{})
		go func() {
			RunSupervised(ctx, testutil.NewTestLogger(), Supervision{Metrics: m}, w)
			close(done)
		}()

		Convey("The panic and the restart are counted under the worker's label", func() {
			for i := 0; i < 2; i++ {
				select {
				case <-w.calledCh:
				case <-time.After(5 * time.Second):
					t.Fatal("the worker was not restarted")
				}
			}
			cancel()
			<-done

			label := map[string]string{"worker": "*worker.panicNTimesWorker"}
			panics, _ := testutil.MetricValue(t, reg, "worker_panics_total", label)
			restarts, _ := testutil.MetricValue(t, reg, "worker_restarts_total", label)
			So(panics, ShouldEqual, 1)
			So(restarts, ShouldEqual, 1)
		})
	})
}

func TestDLQWriterCountsOnlyWrittenRows(t *testing.T) {
	Convey("Given a DLQWriter with metrics", t, func() {
		reg, m := newRegistry()
		var execErr error
		d := NewDLQ(&testutil.MockQueryRunner{ExecFn: func(context.Context, string, ...any) (pgconn.CommandTag, error) {
			return pgconn.CommandTag{}, execErr
		}}, testutil.NewTestLogger())
		d.metrics = m
		label := map[string]string{"event_type": "booking.user.created"}

		Convey("A written row is counted", func() {
			d.Write(context.Background(), "booking.user.created", "booking", map[string]any{"k": "v"}, testutil.ErrDBUnexpected, 3)

			written, _ := testutil.MetricValue(t, reg, "dlq_writes_total", label)
			So(written, ShouldEqual, 1)
		})

		Convey("A row that could not be written is not", func() {
			execErr = testutil.ErrDBUnexpected

			d.Write(context.Background(), "booking.user.created", "booking", map[string]any{"k": "v"}, testutil.ErrDBUnexpected, 3)

			_, seen := testutil.MetricValue(t, reg, "dlq_writes_total", label)
			So(seen, ShouldBeFalse)
		})
	})
}
