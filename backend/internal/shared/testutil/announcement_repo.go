package testutil

import (
	"context"

	admindomain "learnflow_backend/internal/admin/domain"
	"learnflow_backend/internal/shared/pagination"
)

// MockAnnouncementRepo mocks admindomain.AnnouncementRepository with function fields; an unset field panics.
type MockAnnouncementRepo struct {
	CreateAnnouncementFn         func(ctx context.Context, announcement *admindomain.Announcement) (*admindomain.Announcement, error)
	UpdateAnnouncementFn         func(ctx context.Context, announcement *admindomain.Announcement) error
	ApproveAnnouncementFn        func(ctx context.Context, announcementID, userID string) error
	SetExpiredNowAnnouncementFn  func(ctx context.Context, announcementID string) error
	GetAnnouncementsFn           func(ctx context.Context, params pagination.Params) ([]*admindomain.Announcement, int, error)
	GetUnApprovedAnnouncementsFn func(ctx context.Context, params pagination.Params) ([]*admindomain.Announcement, int, error)
	GetApprovedAnnouncementsFn   func(ctx context.Context, params pagination.Params) ([]*admindomain.Announcement, int, error)
	GetExpiredAnnouncementsFn    func(ctx context.Context, params pagination.Params) ([]*admindomain.Announcement, int, error)
	GetAnnouncementByIDFn        func(ctx context.Context, id string) (*admindomain.Announcement, error)
	GetPublicAnnouncementsFn     func(ctx context.Context, params pagination.Params, userID string) ([]*admindomain.AnnouncementPublic, int, error)
}

// CreateAnnouncement delegates to CreateAnnouncementFn.
func (m *MockAnnouncementRepo) CreateAnnouncement(ctx context.Context, announcement *admindomain.Announcement) (*admindomain.Announcement, error) {
	if m.CreateAnnouncementFn == nil {
		panic("MockAnnouncementRepo.CreateAnnouncement not set")
	}

	return m.CreateAnnouncementFn(ctx, announcement)
}

// UpdateAnnouncement delegates to UpdateAnnouncementFn.
func (m *MockAnnouncementRepo) UpdateAnnouncement(ctx context.Context, announcement *admindomain.Announcement) error {
	if m.UpdateAnnouncementFn == nil {
		panic("MockAnnouncementRepo.UpdateAnnouncement not set")
	}

	return m.UpdateAnnouncementFn(ctx, announcement)
}

// ApproveAnnouncement delegates to ApproveAnnouncementFn.
func (m *MockAnnouncementRepo) ApproveAnnouncement(ctx context.Context, announcementID, userID string) error {
	if m.ApproveAnnouncementFn == nil {
		panic("MockAnnouncementRepo.ApproveAnnouncement not set")
	}

	return m.ApproveAnnouncementFn(ctx, announcementID, userID)
}

// SetExpiredNowAnnouncement delegates to SetExpiredNowAnnouncementFn.
func (m *MockAnnouncementRepo) SetExpiredNowAnnouncement(ctx context.Context, announcementID string) error {
	if m.SetExpiredNowAnnouncementFn == nil {
		panic("MockAnnouncementRepo.SetExpiredNowAnnouncement not set")
	}

	return m.SetExpiredNowAnnouncementFn(ctx, announcementID)
}

// GetAnnouncements delegates to GetAnnouncementsFn.
func (m *MockAnnouncementRepo) GetAnnouncements(ctx context.Context, params pagination.Params) ([]*admindomain.Announcement, int, error) {
	if m.GetAnnouncementsFn == nil {
		panic("MockAnnouncementRepo.GetAnnouncements not set")
	}

	return m.GetAnnouncementsFn(ctx, params)
}

// GetUnApprovedAnnouncements delegates to GetUnApprovedAnnouncementsFn.
func (m *MockAnnouncementRepo) GetUnApprovedAnnouncements(ctx context.Context, params pagination.Params) ([]*admindomain.Announcement, int, error) {
	if m.GetUnApprovedAnnouncementsFn == nil {
		panic("MockAnnouncementRepo.GetUnApprovedAnnouncements not set")
	}

	return m.GetUnApprovedAnnouncementsFn(ctx, params)
}

// GetApprovedAnnouncements delegates to GetApprovedAnnouncementsFn.
func (m *MockAnnouncementRepo) GetApprovedAnnouncements(ctx context.Context, params pagination.Params) ([]*admindomain.Announcement, int, error) {
	if m.GetApprovedAnnouncementsFn == nil {
		panic("MockAnnouncementRepo.GetApprovedAnnouncements not set")
	}

	return m.GetApprovedAnnouncementsFn(ctx, params)
}

// GetExpiredAnnouncements delegates to GetExpiredAnnouncementsFn.
func (m *MockAnnouncementRepo) GetExpiredAnnouncements(ctx context.Context, params pagination.Params) ([]*admindomain.Announcement, int, error) {
	if m.GetExpiredAnnouncementsFn == nil {
		panic("MockAnnouncementRepo.GetExpiredAnnouncements not set")
	}

	return m.GetExpiredAnnouncementsFn(ctx, params)
}

// GetAnnouncementByID delegates to GetAnnouncementByIDFn.
func (m *MockAnnouncementRepo) GetAnnouncementByID(ctx context.Context, id string) (*admindomain.Announcement, error) {
	if m.GetAnnouncementByIDFn == nil {
		panic("MockAnnouncementRepo.GetAnnouncementByID not set")
	}

	return m.GetAnnouncementByIDFn(ctx, id)
}

// GetPublicAnnouncements delegates to GetPublicAnnouncementsFn.
func (m *MockAnnouncementRepo) GetPublicAnnouncements(ctx context.Context, params pagination.Params, userID string) ([]*admindomain.AnnouncementPublic, int, error) {
	if m.GetPublicAnnouncementsFn == nil {
		panic("MockAnnouncementRepo.GetPublicAnnouncements not set")
	}

	return m.GetPublicAnnouncementsFn(ctx, params, userID)
}
