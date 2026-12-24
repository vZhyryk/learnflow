package consultationsservice

import (
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/events"
)

// Service implements consultationsdomain.Service.
type Service struct {
	slotRepo    consultationsdomain.SlotRepository
	briefRepo   consultationsdomain.BriefRepository
	bookingRepo consultationsdomain.BookingRepository
	transactor  consultationsdomain.Transactor
	actionRepo  consultationsdomain.AdminActionRepository
	schedule    consultationsdomain.SlotSchedule
	outbox      *events.OutboxWriter
	activityLog consultationsdomain.ActivityRecorder
}

var _ consultationsdomain.Service = (*Service)(nil)

// New returns a new Service wired to the given repositories and slot schedule.
func New(repos Repos, transactor consultationsdomain.Transactor, schedule consultationsdomain.SlotSchedule, outbox *events.OutboxWriter) *Service {
	return &Service{slotRepo: repos.SlotRepo, briefRepo: repos.BriefRepo, bookingRepo: repos.BookingRepo, actionRepo: repos.ActionRepo, activityLog: repos.ActivityLog, transactor: transactor, schedule: schedule, outbox: outbox}
}

// Repos groups the repositories the consultations service depends on.
type Repos struct {
	SlotRepo    consultationsdomain.SlotRepository
	BriefRepo   consultationsdomain.BriefRepository
	BookingRepo consultationsdomain.BookingRepository
	ActionRepo  consultationsdomain.AdminActionRepository
	ActivityLog consultationsdomain.ActivityRecorder
}
