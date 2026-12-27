// Package supportservice holds the support chat use cases.
package supportservice

import (
	"time"

	supportdomain "learnflow_backend/internal/support/domain"
)

// Service implements the support chat use cases.
type Service struct {
	repo         supportdomain.Repository
	audit        supportdomain.AdminActionRepository
	transactor   supportdomain.Transactor
	broadcaster  supportdomain.Broadcaster
	reopenWindow time.Duration
	now          func() time.Time
}

var _ supportdomain.Service = (*Service)(nil)

// New returns a new Service; a non-positive reopenWindow means the default one.
func New(repo supportdomain.Repository, audit supportdomain.AdminActionRepository, transactor supportdomain.Transactor,
	broadcaster supportdomain.Broadcaster, reopenWindow time.Duration) *Service {
	if reopenWindow <= 0 {
		reopenWindow = supportdomain.DefaultReopenWindow
	}
	return &Service{repo: repo, audit: audit, transactor: transactor, broadcaster: broadcaster, reopenWindow: reopenWindow, now: time.Now}
}
