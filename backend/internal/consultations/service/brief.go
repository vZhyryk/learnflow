package consultationservice

import (
	"context"
	"fmt"
	auditdomain "learnflow_backend/internal/audit/domain"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
)

// UpdateContextBrief changes the goal type, goal and context of the user's own brief.
func (srv *Service) UpdateContextBrief(ctx context.Context, req consultationsdomain.UpdateBriefContextRequest) error {
	req.Normalize()
	brief := &consultationsdomain.Brief{ID: req.BriefID, UserID: req.UserID}
	req.Apply(brief)
	return srv.transactor.InTransaction(ctx, func(ctx context.Context) error {
		getBrief, err := srv.briefRepo.GetBriefByID(ctx, req.BriefID)
		if err != nil {
			return fmt.Errorf("service.UpdateContextBrief: %w", err)
		}
		if getBrief.UserID != req.UserID {
			return consultationsdomain.ErrBriefNotFound
		}

		getBooking, err := srv.bookingRepo.GetBookingByBriefID(ctx, req.BriefID)
		if err != nil {
			return fmt.Errorf("service.UpdateContextBrief: %w", err)
		}

		if getBooking.Status != consultationsdomain.CreatedBookingStatus {
			return consultationsdomain.ErrCanceledBooking
		}

		err = srv.briefRepo.UpdateContextBrief(ctx, *brief)
		if err != nil {
			return fmt.Errorf("service.UpdateContextBrief: %w", err)
		}
		return nil
	})
}

// AddNotesToBrief sets the admin's review notes on a brief and audits it.
func (srv *Service) AddNotesToBrief(ctx context.Context, req consultationsdomain.AddBriefNotesRequest) error {
	req.Normalize()
	return srv.transactor.InTransaction(ctx, func(ctx context.Context) error {
		err := srv.briefRepo.AddNotesToBrief(ctx, req.ReviewNotes, req.BriefID)
		if err != nil {
			return fmt.Errorf("service.AddNotesToBrief: %w", err)
		}

		return srv.actionRepo.CreateAdminAction(ctx, &auditdomain.AdminAction{
			AdminUserID: req.AdminUserID,
			ActionType:  auditdomain.ActionAddNotes,
			TargetType:  auditdomain.TargetBrief,
			TargetID:    req.BriefID,
		})
	})
}
