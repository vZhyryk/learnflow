package worker

import (
	"context"
	"learnflow_backend/internal/infrastructure/logger"
	"time"
)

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
