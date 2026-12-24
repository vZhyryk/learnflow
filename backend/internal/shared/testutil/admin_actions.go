package testutil

import (
	"context"

	auditdomain "learnflow_backend/internal/audit/domain"
)

// MockAdminActionRepo mocks the single-method AdminActionRepository that the content, courses, review and article
// services share; an unset function field panics.
type MockAdminActionRepo struct {
	CreateAdminActionFn func(ctx context.Context, action *auditdomain.AdminAction) error
}

// CreateAdminAction delegates to CreateAdminActionFn.
func (m *MockAdminActionRepo) CreateAdminAction(ctx context.Context, action *auditdomain.AdminAction) error {
	if m.CreateAdminActionFn == nil {
		panic("MockAdminActionRepo.CreateAdminAction not set")
	}

	return m.CreateAdminActionFn(ctx, action)
}

// NoopAdminActions returns a mock whose CreateAdminAction always succeeds.
func NoopAdminActions() *MockAdminActionRepo {
	return &MockAdminActionRepo{CreateAdminActionFn: func(context.Context, *auditdomain.AdminAction) error { return nil }}
}

// CapturingAdminActions returns a mock that appends every action to got and returns err.
func CapturingAdminActions(got *[]*auditdomain.AdminAction, err error) *MockAdminActionRepo {
	return &MockAdminActionRepo{CreateAdminActionFn: func(_ context.Context, action *auditdomain.AdminAction) error {
		*got = append(*got, action)
		return err
	}}
}
