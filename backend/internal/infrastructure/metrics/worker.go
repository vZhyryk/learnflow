package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Results of handling one worker message; they are the values of the "result" label.
const (
	ResultSuccess   = "success"
	ResultSkipped   = "skipped"
	ResultDuplicate = "duplicate"
	ResultInvalid   = "invalid"
	ResultRejected  = "rejected"
	ResultFailed    = "failed"
	ResultPublished = "published"
)

var (
	durationBuckets = []float64{.01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60}
	batchBuckets    = []float64{0, 1, 5, 10, 25, 50, 75, 100}
)

// WorkerMetrics holds the Prometheus metrics of the background workers. Every method is safe on a nil receiver, so a
// worker built without metrics (tests, tools) simply records nothing.
type WorkerMetrics struct {
	messages    *prometheus.CounterVec
	retries     *prometheus.CounterVec
	dlqWrites   *prometheus.CounterVec
	process     *prometheus.HistogramVec
	mailer      prometheus.Histogram
	tick        *prometheus.HistogramVec
	batch       *prometheus.HistogramVec
	restarts    *prometheus.CounterVec
	panics      *prometheus.CounterVec
	jobRuns     *prometheus.CounterVec
	jobDuration *prometheus.HistogramVec
	lastSuccess *prometheus.GaugeVec
	cleaned     *prometheus.CounterVec
}

// NewWorkerMetrics creates the worker metrics and registers them with reg.
func NewWorkerMetrics(reg prometheus.Registerer) *WorkerMetrics {
	m := &WorkerMetrics{
		messages: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "worker_messages_total", Help: "Messages handled by a worker, by result.",
		}, []string{"worker", "result"}),
		retries: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "worker_retries_total", Help: "Repeated attempts to process a message.",
		}, []string{"worker"}),
		dlqWrites: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "dlq_writes_total", Help: "Rows written to the dead-letter queue, by event type.",
		}, []string{"event_type"}),
		process: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "worker_process_duration_seconds", Help: "Time a worker spent on one message; its rate is the busy ratio.", Buckets: durationBuckets,
		}, []string{"worker"}),
		mailer: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "mailer_send_duration_seconds", Help: "Time one email took to send.", Buckets: durationBuckets,
		}),
		tick: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "poller_tick_duration_seconds", Help: "Time one poller tick took.", Buckets: durationBuckets,
		}, []string{"worker"}),
		batch: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "poller_batch_entries", Help: "Rows one poller tick picked up; a batch at the query limit means the poller is saturated.", Buckets: batchBuckets,
		}, []string{"worker"}),
		restarts: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "worker_restarts_total", Help: "Times a worker was restarted after its Run returned or panicked.",
		}, []string{"worker"}),
		panics: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "worker_panics_total", Help: "Recovered worker panics.",
		}, []string{"worker"}),
		jobRuns: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "job_runs_total", Help: "Runs of scheduled and cleanup tasks, by result.",
		}, []string{"task", "result"}),
		jobDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "job_duration_seconds", Help: "Time one scheduled or cleanup task run took.", Buckets: durationBuckets,
		}, []string{"task"}),
		lastSuccess: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "job_last_success_timestamp_seconds", Help: "Unix time of the last successful run of a task.",
		}, []string{"task"}),
		cleaned: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "cleanup_deleted_rows_total", Help: "Rows deleted by cleanup tasks.",
		}, []string{"task"}),
	}
	reg.MustRegister(m.messages, m.retries, m.dlqWrites, m.process, m.mailer, m.tick, m.batch, m.restarts, m.panics,
		m.jobRuns, m.jobDuration, m.lastSuccess, m.cleaned)

	return m
}

// ObserveMessage records one handled message and the time the worker spent on it.
func (m *WorkerMetrics) ObserveMessage(worker, result string, d time.Duration) {
	if m == nil {
		return
	}

	m.messages.WithLabelValues(worker, result).Inc()
	m.process.WithLabelValues(worker).Observe(d.Seconds())
}

// AddRetries records the repeated attempts (the attempts after the first) needed for one message.
func (m *WorkerMetrics) AddRetries(worker string, n int) {
	if m == nil || n <= 0 {
		return
	}

	m.retries.WithLabelValues(worker).Add(float64(n))
}

// DLQWrite records one row written to the dead-letter queue.
func (m *WorkerMetrics) DLQWrite(eventType string) {
	if m == nil {
		return
	}

	m.dlqWrites.WithLabelValues(eventType).Inc()
}

// ObserveMailerSend records the duration of one email send.
func (m *WorkerMetrics) ObserveMailerSend(d time.Duration) {
	if m == nil {
		return
	}

	m.mailer.Observe(d.Seconds())
}

// ObserveTick records one poller tick: its duration, the rows it picked up and how many of them were published.
func (m *WorkerMetrics) ObserveTick(worker string, d time.Duration, entries, published int) {
	if m == nil {
		return
	}

	m.tick.WithLabelValues(worker).Observe(d.Seconds())
	m.batch.WithLabelValues(worker).Observe(float64(entries))
	m.messages.WithLabelValues(worker, ResultPublished).Add(float64(published))
	m.messages.WithLabelValues(worker, ResultFailed).Add(float64(entries - published))
}

// InitWorker creates the restart and panic series of a worker at zero, so the first panic is visible to increase().
func (m *WorkerMetrics) InitWorker(worker string) {
	if m == nil {
		return
	}

	m.restarts.WithLabelValues(worker)
	m.panics.WithLabelValues(worker)
}

// WorkerRestarted records a restart of a worker's Run loop.
func (m *WorkerMetrics) WorkerRestarted(worker string) {
	if m == nil {
		return
	}

	m.restarts.WithLabelValues(worker).Inc()
}

// WorkerPanicked records a recovered panic of a worker.
func (m *WorkerMetrics) WorkerPanicked(worker string) {
	if m == nil {
		return
	}

	m.panics.WithLabelValues(worker).Inc()
}

// ObserveJob records one run of a scheduled or cleanup task (the "task" label; "job" is Prometheus's own scrape label); only a successful run moves the last-success time.
func (m *WorkerMetrics) ObserveJob(job string, d time.Duration, err error) {
	if m == nil {
		return
	}

	result := ResultSuccess
	if err != nil {
		result = ResultFailed
	} else {
		m.lastSuccess.WithLabelValues(job).SetToCurrentTime()
	}
	m.jobRuns.WithLabelValues(job, result).Inc()
	m.jobDuration.WithLabelValues(job).Observe(d.Seconds())
}

// AddCleaned records rows deleted by a cleanup job.
func (m *WorkerMetrics) AddCleaned(job string, n int64) {
	if m == nil || n <= 0 {
		return
	}

	m.cleaned.WithLabelValues(job).Add(float64(n))
}
