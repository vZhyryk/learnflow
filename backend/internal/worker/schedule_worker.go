package worker

import (
	"context"
	"fmt"
	"learnflow_backend/internal/infrastructure/logger"
	"time"
)

// ScheduledWorker runs fn once at start and then on every interval; an error from fn is logged and the next run still happens.
// T only distinguishes instantiations at the type level.
type ScheduledWorker[T any] struct {
	interval   time.Duration
	workerName string
	logger     *logger.Logger
	fn         func(ctx context.Context) error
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

func (w *ScheduledWorker[T]) runOnce(ctx context.Context) {
	if err := w.fn(ctx); err != nil {
		w.logger.Error(fmt.Errorf("%s.run: %w", w.workerName, err), map[string]any{"worker": w.workerName})
	}
}

// GenerateSlots tags the ScheduledWorker instantiation that tops up consultation slots.
type GenerateSlots string

// SlotGenerator tops up the consultation slot schedule; consultationservice.Service implements it.
type SlotGenerator interface {
	GenerateSlots(ctx context.Context) error
}

// NewGenerateSlotsWorker returns a ScheduledWorker that tops up consultation slots on every interval (SLOT-01).
func NewGenerateSlotsWorker(jsonLogger *logger.Logger, interval time.Duration, generator SlotGenerator) *ScheduledWorker[GenerateSlots] {
	return NewScheduledWorker[GenerateSlots](jsonLogger, interval, "GenerateSlots", generator.GenerateSlots)
}
