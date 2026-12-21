package activityservice

import (
	"context"
	"fmt"

	activitydomain "learnflow_backend/internal/activity/domain"
	"learnflow_backend/internal/shared/pagination"
)

// Service implements activitydomain.Service.
type Service struct {
	repo activitydomain.ActivityRepository
}

var _ activitydomain.Service = (*Service)(nil)

// New returns a new Service wired to the given repository.
func New(repo activitydomain.ActivityRepository) *Service {
	return &Service{repo: repo}
}

// GetUserHistory implements activitydomain.Service.
func (srv *Service) GetUserHistory(ctx context.Context, userID string, params pagination.Params) ([]*activitydomain.ActivityLog, int, error) {
	entries, total, err := srv.repo.GetUserActivity(ctx, userID, params)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetUserHistory: %w", err)
	}
	return entries, total, nil
}
