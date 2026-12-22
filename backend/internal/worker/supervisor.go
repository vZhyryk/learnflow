package worker

import (
	"context"
	"fmt"
	"runtime/debug"
	"strings"
	"time"

	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/infrastructure/metrics"
	"learnflow_backend/internal/shared/mailer"
)

// restartBackoff is the pause before restarting w.Run after it returns or panics —
// intentionally no max-retry cap, since a worker that exits forever on a transient error is worse.
const restartBackoff = time.Second

// PanicAlerter is told about a worker panic after it was logged; the worker is restarted either way.
type PanicAlerter interface {
	WorkerPanicked(ctx context.Context, workerName string)
}

// RunWithRecovery runs w.Run in a loop, recovering/logging panics and restarting after
// restartBackoff, until ctx is done. Callers own their own WaitGroup bookkeeping.
func RunWithRecovery(ctx context.Context, log *logger.Logger, w Worker) {
	RunSupervised(ctx, log, Supervision{}, w)
}

// Supervision says who is told about a worker's panics and restarts; a zero value only logs.
type Supervision struct {
	Alerter PanicAlerter
	Metrics *metrics.WorkerMetrics
}

// RunSupervised is RunWithRecovery that also reports each panic to the alerter and counts panics and restarts.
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
			sup.Alerter.WorkerPanicked(ctx, workerName(w))
		}
	}()
	w.Run(ctx)
}

func logPanic(log *logger.Logger, r any) {
	log.Error(fmt.Errorf("worker panic: %v", r), map[string]any{
		"stack": string(debug.Stack()),
	})
}

// workerName names a worker by its type without the module path, e.g. "*worker.Poller[worker.OutboxPoller]".
func workerName(w Worker) string {
	return strings.ReplaceAll(fmt.Sprintf("%T", w), "learnflow_backend/internal/", "")
}

// requiredFielder is a payload that lists its mandatory fields and the parts of its idempotency key.
type requiredFielder interface {
	RequiredFields() []events.Field
	GetIdempotencyKey() []string
	GetEmail() string
}

// SchemaField maps one template variable to a value computed from the payload.
type SchemaField[T any] struct {
	Name  string
	Value func(p T, baseURL string) string
}

// ValidatePayload returns an error naming every empty required field of p, prefixed with event.
func ValidatePayload[T requiredFielder](event string, p T) error {
	var missing []string
	for _, f := range p.RequiredFields() {
		if !f.IsValid() {
			missing = append(missing, f.Name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s: invalid payload: missing fields: %v", event, missing)
	}
	return nil
}

// GenerateIdempotencyKey builds the Redis dedupe key: processed:{event}:{key parts joined by ':'}.
func GenerateIdempotencyKey[T requiredFielder](event string, p T) string {
	val := strings.Builder{}
	fmt.Fprintf(&val, "processed:%s", event)
	for _, key := range p.GetIdempotencyKey() {
		fmt.Fprintf(&val, ":%s", key)
	}

	return val.String()
}

// sendEmail renders template with the values of fields and sends it to the payload's recipient, with files attached.
func sendEmail[T requiredFielder](p T, m Mailer, fields []SchemaField[T], baseURL, template string, files []string) error {
	data := make(map[string]string, len(fields))
	for _, f := range fields {
		data[f.Name] = f.Value(p, baseURL)
	}

	return m.Send(template, data, mailer.CCUser{Mail: p.GetEmail()}, files)
}
