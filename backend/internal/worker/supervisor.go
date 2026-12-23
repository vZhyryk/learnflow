package worker

import (
	"context"
	"fmt"
	"runtime/debug"
	"time"

	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/infrastructure/metrics"
)

// restartBackoff is the pause before restarting w.Run after it returns or panics —
// intentionally no max-retry cap, since a worker that exits forever on a transient error is worse.
const restartBackoff = time.Second

// PanicAlerter is told about a worker panic after it was logged; the worker is restarted either way.
type PanicAlerter interface {
	WorkerPanicked(ctx context.Context, workerName string)
}

// Supervision says who is told about a worker's panics and restarts; a zero value only logs.
type Supervision struct {
	Alerter PanicAlerter
	Metrics *metrics.WorkerMetrics
}

// RunSupervised runs w.Run in a loop until ctx is done: a panic is logged, counted and reported to the alerter, and the
// worker is restarted after restartBackoff. Callers own their own WaitGroup bookkeeping.
func RunSupervised(ctx context.Context, log *logger.Logger, sup Supervision, w Worker) {
	label := workerLabel(w)
	for {
		runRecovered(ctx, log, sup, label, w)
		if ctx.Err() != nil {
			return
		}
		sup.Metrics.WorkerRestarted(label)
		select {
		case <-ctx.Done():
			return
		case <-time.After(restartBackoff):
		}
	}
}

// runRecovered runs w.Run once; a panic is logged, counted and, while the context is alive, reported to the alerter.
func runRecovered(ctx context.Context, log *logger.Logger, sup Supervision, label string, w Worker) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		logPanic(log, r)
		sup.Metrics.WorkerPanicked(label)
		if sup.Alerter != nil && ctx.Err() == nil {
			alertPanic(ctx, log, sup.Alerter, label)
		}
	}()
	w.Run(ctx)
}

// alertPanicTimeout bounds the panic alert, so a stuck Redis or database cannot keep the worker from restarting.
const alertPanicTimeout = 10 * time.Second

// alertPanic reports a worker panic to the alerter; a panic or a hang in the alerter must not take the process down.
func alertPanic(ctx context.Context, log *logger.Logger, alerter PanicAlerter, label string) {
	defer func() {
		if r := recover(); r != nil {
			logPanic(log, r)
		}
	}()

	ctx, cancel := context.WithTimeout(ctx, alertPanicTimeout)
	defer cancel()

	alerter.WorkerPanicked(ctx, label)
}

func logPanic(log *logger.Logger, r any) {
	log.Error(fmt.Errorf("worker panic: %v", r), map[string]any{
		"stack": string(debug.Stack()),
	})
}
