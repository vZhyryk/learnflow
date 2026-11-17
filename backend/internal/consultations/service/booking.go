package consultationservice

import (
	"context"
	"fmt"
	auditdomain "learnflow_backend/internal/audit/domain"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/pagination"
	"time"
)

// bookableSlot reads the slot and returns it with its start time when it is available and starts at least
// BookingMinNotice from now; otherwise it returns ErrSlotNotAvailable.
func (srv *Service) bookableSlot(ctx context.Context, slotID string) (*consultationsdomain.Slot, time.Time, error) {
	slot, err := srv.slotRepo.GetSlotByID(ctx, slotID)
	if err != nil {
		return nil, time.Time{}, err
	}

	if slot.Status != consultationsdomain.SlotStatusAvailable {
		return nil, time.Time{}, consultationsdomain.ErrSlotNotAvailable
	}

	startsAt, err := slot.StartsAt(srv.schedule.Location)
	if err != nil {
		return nil, time.Time{}, err
	}

	if startsAt.Before(time.Now().Add(consultationsdomain.BookingMinNotice)) {
		return nil, time.Time{}, consultationsdomain.ErrSlotNotAvailable
	}

	return slot, startsAt, nil
}

// CreateBooking books the slot, stores the brief and creates the booking in one transaction; it returns the booking ID.
func (srv *Service) CreateBooking(ctx context.Context, req consultationsdomain.CreateBookingRequest) (string, error) {
	req.Normalize()

	var id string
	err := srv.transactor.InTransaction(ctx, func(ctx context.Context) error {
		slot, startsAt, err := srv.bookableSlot(ctx, req.SlotID)
		if err != nil {
			return fmt.Errorf("service.CreateBooking: %w", err)
		}

		err = srv.slotRepo.ScheduleBookSlot(ctx, slot.ID, req.UserID)
		if err != nil {
			return fmt.Errorf("service.CreateBooking: %w", err)
		}

		brief, err := srv.briefRepo.CreateBrief(ctx, req.GetBrief(slot.ID))
		if err != nil {
			return fmt.Errorf("service.CreateBooking: %w", err)
		}

		booking, err := srv.bookingRepo.CreateBooking(ctx, req.GetBooking(brief.ID, startsAt))
		if err != nil {
			return fmt.Errorf("service.CreateBooking: %w", err)
		}

		id = booking.ID

		return nil
	})

	return id, err
}

// checkReschedulable refuses a booking that is too close to its start (or no longer live) and a move to the slot it already holds.
func checkReschedulable(booking *consultationsdomain.Booking, newSlotID string) error {
	if !booking.CanReschedule(time.Now()) {
		return consultationsdomain.ErrRescheduleTooLate
	}

	if booking.SlotID == newSlotID {
		return consultationsdomain.ErrSameSlot
	}

	return nil
}

// RescheduleBooking moves the user's own booking to another free slot, at least RescheduleMinNotice before it starts.
func (srv *Service) RescheduleBooking(ctx context.Context, req consultationsdomain.RescheduleBookingRequest) error {
	return srv.transactor.InTransaction(ctx, func(ctx context.Context) error {
		booking, err := srv.bookingRepo.GetBookingByIDByUser(ctx, req.BookingID, req.UserID)
		if err != nil {
			return fmt.Errorf("service.RescheduleBooking: %w", err)
		}

		err = checkReschedulable(booking, req.SlotID)
		if err != nil {
			return err
		}

		err = srv.slotRepo.FreeSlot(ctx, booking.SlotID, req.UserID)
		if err != nil {
			return fmt.Errorf("service.RescheduleBooking: %w", err)
		}

		slot, startsAt, err := srv.bookableSlot(ctx, req.SlotID)
		if err != nil {
			return fmt.Errorf("service.RescheduleBooking: %w", err)
		}

		err = srv.slotRepo.ScheduleBookSlot(ctx, slot.ID, req.UserID)
		if err != nil {
			return fmt.Errorf("service.RescheduleBooking: %w", err)
		}

		err = srv.briefRepo.UpdateSlotBrief(ctx, booking.BriefID, req.UserID, slot.ID)
		if err != nil {
			return fmt.Errorf("service.RescheduleBooking: %w", err)
		}

		err = srv.bookingRepo.UpdateBookingSlot(ctx, booking.ID, slot.ID, startsAt)
		if err != nil {
			return fmt.Errorf("service.RescheduleBooking: %w", err)
		}

		// TODO: Notify user that booking was reschedulled
		return nil
	})
}

// ConfirmBooking confirms a created booking and audits the admin action.
func (srv *Service) ConfirmBooking(ctx context.Context, id, adminID string) error {
	return srv.transactor.InTransaction(ctx, func(ctx context.Context) error {
		_, err := srv.bookingRepo.GetBookingByIDByAdmin(ctx, id)
		if err != nil {
			return fmt.Errorf("service.ConfirmBooking: %w", err)
		}

		err = srv.bookingRepo.ConfirmBooking(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.ConfirmBooking: %w", err)
		}
		return srv.actionRepo.CreateAdminAction(ctx, &auditdomain.AdminAction{
			AdminUserID: adminID,
			ActionType:  auditdomain.ActionConfirmBooking,
			TargetType:  auditdomain.TargetBooking,
			TargetID:    id,
		})
	})
}

// CancelBookingByUser cancels the user's own booking and frees its slot.
func (srv *Service) CancelBookingByUser(ctx context.Context, id, userID string) error {
	return srv.transactor.InTransaction(ctx, func(ctx context.Context) error {
		booking, err := srv.bookingRepo.GetBookingByIDByUser(ctx, id, userID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByUser: %w", err)
		}

		if booking.IsLive() && !booking.CanCancel(time.Now()) {
			return consultationsdomain.ErrCancelTooLate
		}

		err = srv.bookingRepo.CancelBookingByUser(ctx, id, userID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByUser: %w", err)
		}

		err = srv.slotRepo.FreeSlot(ctx, booking.SlotID, userID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByUser: %w", err)
		}
		// TODO: Notify admin that booking was cancelled
		return nil
	})
}

// CancelBookingByAdmin cancels a booking for an admin, frees its slot and audits the action.
func (srv *Service) CancelBookingByAdmin(ctx context.Context, id, adminID string) error {
	return srv.transactor.InTransaction(ctx, func(ctx context.Context) error {
		booking, err := srv.bookingRepo.GetBookingByIDByAdmin(ctx, id)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByAdmin: %w", err)
		}

		err = srv.bookingRepo.CancelBookingByAdmin(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByAdmin: %w", err)
		}

		err = srv.slotRepo.FreeSlot(ctx, booking.SlotID, adminID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByAdmin: %w", err)
		}

		// TODO: Notify user that booking was cancelled

		return srv.actionRepo.CreateAdminAction(ctx, &auditdomain.AdminAction{
			AdminUserID: adminID,
			ActionType:  auditdomain.ActionCancelBooking,
			TargetType:  auditdomain.TargetBooking,
			TargetID:    id,
		})
	})
}

// CompleteBooking completes a confirmed booking and audits the admin action.
func (srv *Service) CompleteBooking(ctx context.Context, id, adminID string) error {
	return srv.transactor.InTransaction(ctx, func(ctx context.Context) error {
		booking, err := srv.bookingRepo.GetBookingByIDByAdmin(ctx, id)
		if err != nil {
			return fmt.Errorf("service.CompleteBooking: %w", err)
		}

		slot, err := srv.slotRepo.GetSlotByID(ctx, booking.SlotID)
		if err != nil {
			return fmt.Errorf("service.CompleteBooking: %w", err)
		}

		end := booking.ScheduledAt.Add(time.Duration(slot.DurationMinutes) * time.Minute)
		if end.After(time.Now()) {
			return consultationsdomain.ErrConsultationNotFinished
		}

		err = srv.bookingRepo.CompleteBooking(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.CompleteBooking: %w", err)
		}

		return srv.actionRepo.CreateAdminAction(ctx, &auditdomain.AdminAction{
			AdminUserID: adminID,
			ActionType:  auditdomain.ActionCompleteBooking,
			TargetType:  auditdomain.TargetBooking,
			TargetID:    id,
		})
	})
}

func (srv *Service) SetNoShowBooking(ctx context.Context, id, adminID string) error {
	return srv.transactor.InTransaction(ctx, func(ctx context.Context) error {
		booking, err := srv.bookingRepo.GetBookingByIDByAdmin(ctx, id)
		if err != nil {
			return fmt.Errorf("service.SetNoShowBooking: %w", err)
		}

		slot, err := srv.slotRepo.GetSlotByID(ctx, booking.SlotID)
		if err != nil {
			return fmt.Errorf("service.SetNoShowBooking: %w", err)
		}

		end := booking.ScheduledAt.Add(time.Duration(slot.DurationMinutes) * time.Minute)
		if end.After(time.Now()) {
			return consultationsdomain.ErrConsultationNotFinished
		}

		err = srv.bookingRepo.SetNoShowBooking(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.SetNoShowBooking: %w", err)
		}

		return srv.actionRepo.CreateAdminAction(ctx, &auditdomain.AdminAction{
			AdminUserID: adminID,
			ActionType:  auditdomain.ActionSetNoShowBooking,
			TargetType:  auditdomain.TargetBooking,
			TargetID:    id,
		})
	})
}

// GetUserBookings returns a page of the user's bookings and their total.
func (srv *Service) GetUserBookings(ctx context.Context, userID string, params pagination.Params) ([]*consultationsdomain.UserBooking, int, error) {
	bookings, count, err := srv.bookingRepo.GetUserBookings(ctx, userID, params)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetUserBookings: %w", err)
	}

	return bookings, count, nil
}

// GetAdminBookings returns a page of bookings for admins, narrowed by the filters, and their total.
func (srv *Service) GetAdminBookings(ctx context.Context, filters consultationsdomain.GetAdminBookingFilters, params pagination.Params) ([]*consultationsdomain.AdminBooking, int, error) {
	bookings, count, err := srv.bookingRepo.GetAdminBookings(ctx, filters, params)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetAdminBookings: %w", err)
	}

	return bookings, count, nil
}

// AddNotesToBooking sets the admin's notes on a booking and audits the action.
func (srv *Service) AddNotesToBooking(ctx context.Context, req consultationsdomain.AddBookingNotesRequest) error {
	req.Normalize()
	return srv.transactor.InTransaction(ctx, func(ctx context.Context) error {
		err := srv.bookingRepo.AddNotesToBooking(ctx, req.Notes, req.BookingID)
		if err != nil {
			return fmt.Errorf("service.AddNotesToBooking: %w", err)
		}

		return srv.actionRepo.CreateAdminAction(ctx, &auditdomain.AdminAction{
			AdminUserID: req.AdminUserID,
			ActionType:  auditdomain.ActionAddNotes,
			TargetType:  auditdomain.TargetBooking,
			TargetID:    req.BookingID,
		})
	})
}
