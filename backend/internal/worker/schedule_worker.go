package worker

import (
	"context"
	"errors"
	"fmt"
	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/infrastructure/metrics"
	"time"
)

// ScheduledWorker runs fn once at start and then on every interval; an error from fn is logged and the next run still happens.
// T only distinguishes instantiations at the type level.
type ScheduledWorker[T any] struct {
	interval   time.Duration
	workerName string
	logger     *logger.Logger
	fn         func(ctx context.Context) error
	metrics    *metrics.WorkerMetrics
}

// NewScheduledWorker returns a ScheduledWorker that calls fn on the given interval.
func NewScheduledWorker[T any](jsonLogger *logger.Logger, interval time.Duration, workerName string, fn func(ctx context.Context) error) *ScheduledWorker[T] {
	return &ScheduledWorker[T]{logger: jsonLogger, interval: interval, workerName: workerName, fn: fn}
}

// Run calls fn once at start, then every interval until ctx is cancelled.
func (w *ScheduledWorker[T]) Run(ctx context.Context) {
	w.runOnce(ctx)

	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.runOnce(ctx)
		}
	}
}

func (w *ScheduledWorker[T]) attachMetrics(m *metrics.WorkerMetrics) { w.metrics = m }

func (w *ScheduledWorker[T]) metricName() string { return w.workerName }

func (w *ScheduledWorker[T]) runOnce(ctx context.Context) {
	start := time.Now()
	err := w.fn(ctx)
	if errors.Is(err, context.Canceled) {
		return
	}

	w.metrics.ObserveJob(w.workerName, time.Since(start), err)
	if err != nil {
		w.logger.Error(fmt.Errorf("%s.run: %w", w.workerName, err), map[string]any{"worker": w.workerName})
	}
}

// GenerateSlots tags the ScheduledWorker instantiation that tops up consultation slots.
type GenerateSlots string

// SlotGenerator tops up the consultation slot schedule; consultationservice.Service implements it.
type SlotGenerator interface {
	GenerateSlots(ctx context.Context) error
}

// ExpireBookings tags the ScheduledWorker instantiation that releases unconfirmed bookings.
type ExpireBookings string

// BookingExpirer cancels bookings nobody confirmed; consultationservice.Service implements it.
type BookingExpirer interface {
	ExpireUnconfirmedBookings(ctx context.Context) error
}

// NewExpireBookingsWorker returns a ScheduledWorker that releases unconfirmed bookings on every interval.
func NewExpireBookingsWorker(jsonLogger *logger.Logger, interval time.Duration, expirer BookingExpirer) *ScheduledWorker[ExpireBookings] {
	return NewScheduledWorker[ExpireBookings](jsonLogger, interval, nameExpireBookings, expirer.ExpireUnconfirmedBookings)
}

// NewGenerateSlotsWorker returns a ScheduledWorker that tops up consultation slots on every interval (SLOT-01).
func NewGenerateSlotsWorker(jsonLogger *logger.Logger, interval time.Duration, generator SlotGenerator) *ScheduledWorker[GenerateSlots] {
	return NewScheduledWorker[GenerateSlots](jsonLogger, interval, nameGenerateSlots, generator.GenerateSlots)
}
