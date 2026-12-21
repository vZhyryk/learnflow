package consultationservice

import (
	"context"
	"errors"
	"fmt"
	activitydomain "learnflow_backend/internal/activity/domain"
	auditdomain "learnflow_backend/internal/audit/domain"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/stringsx"
	loctime "learnflow_backend/internal/infrastructure/time"
	"learnflow_backend/internal/shared/pagination"
	"time"
)

// bookableSlot reads the slot and returns it with its start time when it is available, belongs to an active
// consultant and starts at least BookingMinNotice from now; otherwise it returns ErrSlotNotAvailable.
func (srv *Service) bookableSlot(ctx context.Context, slotID string) (*consultationsdomain.Slot, time.Time, error) {
	slot, err := srv.slotRepo.GetSlotByID(ctx, slotID)
	if err != nil {
		return nil, time.Time{}, err
	}

	if slot.Status != consultationsdomain.SlotStatusAvailable {
		return nil, time.Time{}, consultationsdomain.ErrSlotNotAvailable
	}

	consultant, err := srv.slotRepo.GetUserByID(ctx, slot.ConsultantID)
	if errors.Is(err, consultationsdomain.ErrUserNotFound) {
		return nil, time.Time{}, consultationsdomain.ErrSlotNotAvailable
	}
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("service.bookableSlot: %w", err)
	}
	if !consultant.Active {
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

		if err = srv.notifyCreated(ctx, booking.ID, slot, &req); err != nil {
			return fmt.Errorf("service.CreateBooking: %w", err)
		}

		err = srv.recordActivity(ctx, booking.UserID, activitydomain.EventTypeCreate, booking.ID)
		if err != nil {
			return fmt.Errorf("service.CreateBooking: activity log: %w", err)
		}

		return nil
	})

	return id, err
}

// notifyCreated emails the consultant about the new booking and confirms it to the client; inactive recipients are skipped.
func (srv *Service) notifyCreated(ctx context.Context, bookingID string, slot *consultationsdomain.Slot, req *consultationsdomain.CreateBookingRequest) error {
	client, err := srv.slotRepo.GetUserByID(ctx, req.UserID)
	if err != nil {
		return fmt.Errorf("service.notifyCreated: %w", err)
	}

	consultant, err := srv.slotRepo.GetUserByID(ctx, slot.ConsultantID)
	if err != nil {
		return fmt.Errorf("service.notifyCreated: %w", err)
	}

	duration, err := loctime.FormatDurationMinutes(slot.DurationMinutes)
	if err != nil {
		return fmt.Errorf("service.notifyCreated: %w", err)
	}

	start, err := srv.formatSlotStart(slot)
	if err != nil {
		return fmt.Errorf("service.notifyCreated: %w", err)
	}

	toConsultant := events.BookingCreatedPayload{
		RecipientID:    consultant.ID,
		BookingID:      bookingID,
		ConsultantName: consultant.FirstName,
		ClientName:     stringsx.FullName(client.FirstName, client.LastName),
		Start:          start,
		Duration:       duration,
		GoalType:       req.GoalType.Label(),
		Goal:           req.Goal,
		Email:          consultant.Email,
	}
	if err = srv.emitTo(ctx, consultant, bookingID, events.EventBookingAdminCreated, toConsultant); err != nil {
		return fmt.Errorf("service.notifyCreated: %w", err)
	}

	toClient := events.BookingCreatedPayload{
		RecipientID:    client.ID,
		BookingID:      bookingID,
		ConsultantName: stringsx.FullName(consultant.FirstName, consultant.LastName),
		ClientName:     client.FirstName,
		Start:          start,
		Duration:       duration,
		GoalType:       req.GoalType.Label(),
		Email:          client.Email,
	}
	if err = srv.emitTo(ctx, client, bookingID, events.EventBookingUserCreated, toClient); err != nil {
		return fmt.Errorf("service.notifyCreated: %w", err)
	}

	return nil
}

// ConfirmBooking confirms a created booking and audits the admin action.
func (srv *Service) ConfirmBooking(ctx context.Context, id, adminID string) error {
	return srv.transactor.InTransaction(ctx, func(ctx context.Context) error {
		_, err := srv.bookingRepo.GetBookingByIDByAdmin(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.ConfirmBooking: %w", err)
		}

		err = srv.bookingRepo.ConfirmBooking(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.ConfirmBooking: %w", err)
		}
		return srv.auditBooking(ctx, "ConfirmBooking", auditdomain.ActionConfirmBooking, id, adminID, nil)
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

		slot, err := srv.freeBookedSlot(ctx, booking.SlotID, userID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByUser: %w", err)
		}

		if err = srv.notifyCancelled(ctx, booking, slot, cancelledByClient); err != nil {
			return fmt.Errorf("service.CancelBookingByUser: %w", err)
		}

		err = srv.recordActivity(ctx, booking.UserID, activitydomain.EventTypeCancel, booking.ID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByUser: activity log: %w", err)
		}

		return nil
	})
}

// CancelBookingByAdmin cancels a booking for an admin, frees its slot and audits the action.
func (srv *Service) CancelBookingByAdmin(ctx context.Context, id, adminID string) error {
	return srv.transactor.InTransaction(ctx, func(ctx context.Context) error {
		booking, err := srv.bookingRepo.GetBookingByIDByAdmin(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByAdmin: %w", err)
		}

		err = srv.bookingRepo.CancelBookingByAdmin(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByAdmin: %w", err)
		}

		slot, err := srv.freeBookedSlot(ctx, booking.SlotID, adminID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByAdmin: %w", err)
		}

		if err = srv.notifyCancelled(ctx, booking, slot, cancelledByConsultant); err != nil {
			return fmt.Errorf("service.CancelBookingByAdmin: %w", err)
		}
		return srv.auditBooking(ctx, "CancelBookingByAdmin", auditdomain.ActionCancelBooking, id, adminID, map[string]any{"slotID": slot.ID})
	})
}

// cancelledBy says who cancelled a booking; only the other party is notified.
type cancelledBy int

const (
	cancelledByClient cancelledBy = iota
	cancelledByConsultant
)

// freeBookedSlot frees the slot of a live booking; a slot that is not booked means broken data, reported as ErrBookedSlotNotBooked.
func (srv *Service) freeBookedSlot(ctx context.Context, slotID, updatedBy string) (*consultationsdomain.Slot, error) {
	slot, err := srv.slotRepo.FreeSlot(ctx, slotID, updatedBy)
	if errors.Is(err, consultationsdomain.ErrSlotNotAvailable) {
		return nil, fmt.Errorf("service.freeBookedSlot: slot %s: %w", slotID, consultationsdomain.ErrBookedSlotNotBooked)
	}
	if err != nil {
		return nil, fmt.Errorf("service.freeBookedSlot: %w", err)
	}

	return slot, nil
}

// notifyCancelled emails the party who did not cancel (the consultant when the client cancelled, the client otherwise),
// unless that party's account is inactive: a missing email must not block the cancel.
func (srv *Service) notifyCancelled(ctx context.Context, booking *consultationsdomain.Booking, slot *consultationsdomain.Slot, by cancelledBy) error {
	client, err := srv.slotRepo.GetUserByID(ctx, booking.UserID)
	if err != nil {
		return fmt.Errorf("service.notifyCancelled: %w", err)
	}

	consultant, err := srv.slotRepo.GetUserByID(ctx, slot.ConsultantID)
	if err != nil {
		return fmt.Errorf("service.notifyCancelled: %w", err)
	}

	duration, err := loctime.FormatDurationMinutes(slot.DurationMinutes)
	if err != nil {
		return fmt.Errorf("service.notifyCancelled: %w", err)
	}

	start, err := srv.formatSlotStart(slot)
	if err != nil {
		return fmt.Errorf("service.notifyCancelled: %w", err)
	}

	recipient, eventType := consultant, events.EventBookingAdminCancelled
	payload := events.BookingCancelPayload{
		RecipientID:    consultant.ID,
		BookingID:      booking.ID,
		ConsultantName: consultant.FirstName,
		ClientName:     stringsx.FullName(client.FirstName, client.LastName),
		Start:          start,
		Duration:       duration,
		Email:          consultant.Email,
	}
	if by == cancelledByConsultant {
		recipient, eventType = client, events.EventBookingUserCancelled
		payload.ConsultantName = stringsx.FullName(consultant.FirstName, consultant.LastName)
		payload.ClientName = client.FirstName
		payload.Email = client.Email
		payload.RecipientID = client.ID
	}

	if err = srv.emitTo(ctx, recipient, booking.ID, eventType, payload); err != nil {
		return fmt.Errorf("service.notifyCancelled: %w", err)
	}

	return nil
}

// CompleteBooking completes a confirmed booking and audits the admin action.
func (srv *Service) CompleteBooking(ctx context.Context, id, adminID string) error {
	return srv.finishBooking(ctx, "CompleteBooking", auditdomain.ActionCompleteBooking, id, adminID, srv.bookingRepo.CompleteBooking)
}

// SetNoShowBooking marks a confirmed booking as a no-show and audits the admin action.
func (srv *Service) SetNoShowBooking(ctx context.Context, id, adminID string) error {
	return srv.finishBooking(ctx, "SetNoShowBooking", auditdomain.ActionSetNoShowBooking, id, adminID, srv.bookingRepo.SetNoShowBooking)
}

// finishBooking closes a booking whose consultation is over with finish, then audits the admin action.
func (srv *Service) finishBooking(
	ctx context.Context, method string, actionType auditdomain.AdminActionType, id, adminID string,
	finish func(ctx context.Context, id, adminID string) error,
) error {
	return srv.transactor.InTransaction(ctx, func(ctx context.Context) error {
		booking, err := srv.bookingRepo.GetBookingByIDByAdmin(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.%s: %w", method, err)
		}

		slot, err := srv.slotRepo.GetSlotByID(ctx, booking.SlotID)
		if err != nil {
			return fmt.Errorf("service.%s: %w", method, err)
		}

		end := booking.ScheduledAt.Add(time.Duration(slot.DurationMinutes) * time.Minute)
		if end.After(time.Now()) {
			return consultationsdomain.ErrConsultationNotFinished
		}

		err = finish(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.%s: %w", method, err)
		}

		if actionType == auditdomain.ActionCompleteBooking {
			err = srv.recordActivity(ctx, booking.UserID, activitydomain.EventTypeComplete, booking.ID)
			if err != nil {
				return fmt.Errorf("service.%s: activity log: %w", method, err)
			}
		}

		return srv.auditBooking(ctx, method, actionType, id, adminID, nil)
	})
}

// auditBooking records an admin action on a booking, wrapping a failure with the calling method.
func (srv *Service) auditBooking(ctx context.Context, method string, actionType auditdomain.AdminActionType, id, adminID string, details map[string]any) error {
	action := &auditdomain.AdminAction{
		AdminUserID: adminID,
		ActionType:  actionType,
		TargetType:  auditdomain.TargetBooking,
		TargetID:    id,
	}

	if details != nil {
		action.Details = details
	}

	err := srv.actionRepo.CreateAdminAction(ctx, action)
	if err != nil {
		return fmt.Errorf("service.%s: audit: %w", method, err)
	}

	return nil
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
		_, err := srv.bookingRepo.GetBookingByIDByAdmin(ctx, req.BookingID, req.AdminUserID)
		if err != nil {
			return fmt.Errorf("service.AddNotesToBooking: %w", err)
		}

		err = srv.bookingRepo.AddNotesToBooking(ctx, req.Notes, req.BookingID)
		if err != nil {
			return fmt.Errorf("service.AddNotesToBooking: %w", err)
		}

		return srv.auditBooking(ctx, "AddNotesToBooking", auditdomain.ActionAddNotes, req.BookingID, req.AdminUserID, nil)
	})
}

// recordActivity writes a booking event to the user's activity log in the current transaction.
func (srv *Service) recordActivity(ctx context.Context, userID string, event activitydomain.EventType, bookingID string) error {
	return srv.activityLog.InsertLog(ctx, &userID, string(event), string(activitydomain.ResourceTypeBooking), bookingID, nil)
}
