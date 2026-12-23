package main

import (
	"context"
	"sort"
	"testing"
	"time"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/metrics"
	"learnflow_backend/internal/shared/mailer"
	"learnflow_backend/internal/shared/testutil"
	"learnflow_backend/internal/worker"

	"github.com/prometheus/client_golang/prometheus"
	. "github.com/smartystreets/goconvey/convey"
)

func TestQueueNames(t *testing.T) {
	Convey("Given the known event types", t, func() {
		names := queueNames()

		Convey("There is one queue per event type, in the same order", func() {
			known := events.KnownEventTypes()

			So(names, ShouldHaveLength, len(known))
			for i, eventType := range known {
				So(names[i], ShouldEqual, string(eventType))
			}
		})
	})
}

func TestStartWorkers(t *testing.T) {
	Convey("Given an app and two workers that run until their context ends", t, func() {
		app := &App{Logger: testutil.NewTestLogger()}
		started := make(chan string, 2)
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)

		startWorkers(ctx, app, worker.Supervision{}, []worker.Worker{
			&blockingWorker{name: "a", started: started},
			&blockingWorker{name: "b", started: started},
		})

		Convey("Both are started, tracked by the wait group and stop with the context", func() {
			got := []string{<-started, <-started}
			sort.Strings(got)
			So(got, ShouldResemble, []string{"a", "b"})

			cancel()
			So(waitForWorkers(&app.Wg, 5*time.Second), ShouldBeTrue)
		})
	})
}

type blockingWorker struct {
	name    string
	started chan<- string
}

func (w *blockingWorker) Run(ctx context.Context) {
	w.started <- w.name
	<-ctx.Done()
}

func TestBuildWorkers(t *testing.T) {
	Convey("Given the dependencies of the worker process", t, func() {
		log := testutil.NewTestLogger()
		redisInstance := testutil.UnreachableRedisInstance()
		app := &App{
			Logger:    log,
			Publisher: events.NewRedisPublisher(redisInstance.Raw()),
			Mailer:    mailer.New(587, "stub", "", "", ""),
		}
		deps := workerDeps{
			app: app, redis: redisInstance, transactor: testutil.NoopTransactor{},
			alerter: worker.NewFailedJobAlerter(&testutil.MockQueryRunner{}, testutil.NoopTransactor{}, testutil.NewNoopOutbox(), redisInstance.Raw(), log),
			baseURL: "https://example.com",
		}

		Convey("Every worker has its own metric label, so no two share a series", func() {
			workers := buildWorkers(deps)
			reg := prometheus.NewRegistry()
			worker.AttachMetrics(workers, metrics.NewWorkerMetrics(reg))

			families, err := reg.Gather()
			So(err, ShouldBeNil)
			var series int
			for _, f := range families {
				if f.GetName() == "worker_panics_total" {
					series = len(f.GetMetric())
				}
			}

			So(workers, ShouldNotBeEmpty)
			So(series, ShouldEqual, len(workers))
		})
	})
}

func TestNewConsultationService(t *testing.T) {
	Convey("The consultations service the slot generation worker calls is wired", t, func() {
		So(newConsultationService(nil, testutil.NoopTransactor{}, consultationsdomain.SlotSchedule{}, nil), ShouldNotBeNil)
	})
}
