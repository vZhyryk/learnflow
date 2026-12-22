package worker

import (
	"errors"
	"learnflow_backend/internal/infrastructure/metrics"
)

// metricsAttacher is implemented by the workers that record metrics.
type metricsAttacher interface {
	attachMetrics(m *metrics.WorkerMetrics)
}

// metricNamer gives the "worker" label value of a worker.
type metricNamer interface {
	metricName() string
}

// AttachMetrics hands m to every worker that records metrics, so constructors and tests need no metrics argument.
func AttachMetrics(workers []Worker, m *metrics.WorkerMetrics) {
	for _, w := range workers {
		if a, ok := w.(metricsAttacher); ok {
			a.attachMetrics(m)
		}
	}
}

// workerLabel is the "worker" label value of w: its own name, or its type when it has none.
func workerLabel(w Worker) string {
	if n, ok := w.(metricNamer); ok {
		return n.metricName()
	}

	return workerName(w)
}

// messageErrorResult classifies a message that could not be taken up.
func messageErrorResult(err error) string {
	switch {
	case errors.Is(err, errAlreadyProcessed):
		return metrics.ResultDuplicate
	case errors.Is(err, errNotEmailAnnouncement):
		return metrics.ResultSkipped
	case errors.Is(err, errInvalidPayload):
		return metrics.ResultInvalid
	default:
		return metrics.ResultRejected
	}
}
