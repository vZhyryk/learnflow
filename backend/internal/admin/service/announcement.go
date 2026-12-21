package adminservice

import (
	"context"
	"errors"
	"fmt"
	admindomain "learnflow_backend/internal/admin/domain"
	auditdomain "learnflow_backend/internal/audit/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/validator"
)

// CreateAnnouncement creates a new announcement and returns its ID.
func (s *Service) CreateAnnouncement(ctx context.Context, req admindomain.CreateAnnouncementRequest) (announcementID string, err error) {
	err = s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		announcement, createErr := s.announRepo.CreateAnnouncement(ctx, &admindomain.Announcement{
			Title:           req.Title,
			Body:            req.Body,
			EntityID:        req.EntityID,
			EntityType:      req.EntityType,
			Channels:        req.Channels,
			ExpiresAt:       req.ExpiresAt,
			CreatedByUserID: req.CreatedByUserID,
		})

		if createErr != nil {
			return fmt.Errorf("service.CreateAnnouncement: %w", createErr)
		}

		announcementID = announcement.ID

		return s.actionRepo.CreateAdminAction(ctx, &auditdomain.AdminAction{
			AdminUserID: req.CreatedByUserID,
			ActionType:  auditdomain.ActionCreateItem,
			TargetType:  auditdomain.TargetAnnouncement,
			TargetID:    announcementID,
		})
	})

	return announcementID, err
}

// UpdateAnnouncement applies req to an existing announcement.
func (s *Service) UpdateAnnouncement(ctx context.Context, req admindomain.UpdateAnnouncementRequest) error {
	return s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		announcement, err := s.announRepo.GetAnnouncementByID(ctx, req.ID)
		if err != nil {
			return fmt.Errorf("service.UpdateAnnouncement: %w", err)
		}

		if announcement.ApprovedAt != nil {
			return admindomain.ErrAnnouncementApproved
		}

		req.Apply(announcement)

		if (announcement.EntityType == nil) != (announcement.EntityID == nil) {
			return admindomain.ErrEntityDataMisMatch
		}

		if err := s.announRepo.UpdateAnnouncement(ctx, announcement); err != nil {
			// The row was read above, so "not found" here means a concurrent approve won the race.
			if errors.Is(err, admindomain.ErrAnnouncementNotFound) {
				return admindomain.ErrAnnouncementApproved
			}
			return fmt.Errorf("service.UpdateAnnouncement: %w", err)
		}

		return s.actionRepo.CreateAdminAction(ctx, &auditdomain.AdminAction{
			AdminUserID: req.UpdatedByUserID,
			ActionType:  auditdomain.ActionUpdateItem,
			TargetType:  auditdomain.TargetAnnouncement,
			TargetID:    req.ID,
		})
	})
}

// ApproveAnnouncement marks an announcement as approved by the given user.
func (s *Service) ApproveAnnouncement(ctx context.Context, announcementID, userID string) error {
	if !validator.IsValidUUID(announcementID) {
		return admindomain.ErrInvalidID
	}

	return s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		err := s.announRepo.ApproveAnnouncement(ctx, announcementID, userID)
		if err != nil {
			return fmt.Errorf("service.ApproveAnnouncement: %w", err)
		}

		payload := events.AnnouncementPayload{
			AnnouncementID: announcementID,
		}

		err = s.actionRepo.CreateAdminAction(ctx, &auditdomain.AdminAction{
			AdminUserID: userID,
			ActionType:  auditdomain.ActionApproveItem,
			TargetType:  auditdomain.TargetAnnouncement,
			TargetID:    announcementID,
		})

		if err != nil {
			return fmt.Errorf("service.ApproveAnnouncement: %w", err)
		}

		return s.outbox.Emit(ctx, events.AggregationTypeAnnouncement, announcementID, events.EventAnnouncementApprove, payload)
	})
}

// GetAnnouncements returns a paginated list of all announcements.
func (s *Service) GetAnnouncements(ctx context.Context, params pagination.Params) ([]*admindomain.Announcement, int, error) {
	list, total, err := s.announRepo.GetAnnouncements(ctx, params)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetAnnouncements: %w", err)
	}

	return list, total, nil
}

// GetUnApprovedAnnouncements returns a paginated list of announcements pending approval.
func (s *Service) GetUnApprovedAnnouncements(ctx context.Context, params pagination.Params) ([]*admindomain.Announcement, int, error) {
	list, total, err := s.announRepo.GetUnApprovedAnnouncements(ctx, params)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetUnApprovedAnnouncements: %w", err)
	}

	return list, total, nil
}

// GetApprovedAnnouncements returns a paginated list of approved announcements.
func (s *Service) GetApprovedAnnouncements(ctx context.Context, params pagination.Params) ([]*admindomain.Announcement, int, error) {
	list, total, err := s.announRepo.GetApprovedAnnouncements(ctx, params)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetApprovedAnnouncements: %w", err)
	}

	return list, total, nil
}

// GetPublicAnnouncements returns a paginated list of approved banner announcements visible to userID.
func (s *Service) GetPublicAnnouncements(ctx context.Context, params pagination.Params, userID string) ([]*admindomain.AnnouncementPublic, int, error) {
	list, total, err := s.announRepo.GetPublicAnnouncements(ctx, params, userID)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetPublicAnnouncements: %w", err)
	}

	return list, total, nil
}

// GetExpiredAnnouncements returns a paginated list of expired announcements.
func (s *Service) GetExpiredAnnouncements(ctx context.Context, params pagination.Params) ([]*admindomain.Announcement, int, error) {
	list, total, err := s.announRepo.GetExpiredAnnouncements(ctx, params)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetExpiredAnnouncements: %w", err)
	}

	return list, total, nil
}

// SetExpiredNowAnnouncement ends an announcement early by setting expires_at to now and audits it as an update.
func (s *Service) SetExpiredNowAnnouncement(ctx context.Context, announcementID, userID string) error {
	if !validator.IsValidUUID(announcementID) {
		return admindomain.ErrInvalidID
	}

	return s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		err := s.announRepo.SetExpiredNowAnnouncement(ctx, announcementID)
		if err != nil {
			return fmt.Errorf("service.SetExpiredNowAnnouncement: %w", err)
		}

		err = s.actionRepo.CreateAdminAction(ctx, &auditdomain.AdminAction{
			AdminUserID: userID,
			ActionType:  auditdomain.ActionUpdateItem,
			TargetType:  auditdomain.TargetAnnouncement,
			TargetID:    announcementID,
			Details:     map[string]any{"expired_at": true},
		})

		if err != nil {
			return fmt.Errorf("service.SetExpiredNowAnnouncement: %w", err)
		}

		return nil
	})
}
