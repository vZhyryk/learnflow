package consultationsservice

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

// bookableSlot reads the slot and returns it with its consultant and start time when it is available, belongs to an
// active admin and starts at least BookingMinNotice from now; otherwise it returns ErrSlotNotAvailable.
func (s *Service) bookableSlot(ctx context.Context, slotID string) (*consultationsdomain.Slot, *consultationsdomain.User, time.Time, error) {
	slot, err := s.slotRepo.GetSlotByID(ctx, slotID)
	if err != nil {
		return nil, nil, time.Time{}, err
	}

	if slot.Status != consultationsdomain.SlotStatusAvailable {
		return nil, nil, time.Time{}, consultationsdomain.ErrSlotNotAvailable
	}

	consultant, err := s.slotRepo.GetUserByID(ctx, slot.ConsultantID)
	if errors.Is(err, consultationsdomain.ErrUserNotFound) {
		return nil, nil, time.Time{}, consultationsdomain.ErrSlotNotAvailable
	}
	if err != nil {
		return nil, nil, time.Time{}, fmt.Errorf("service.bookableSlot: %w", err)
	}
	if !consultant.Active || !consultant.Admin {
		return nil, nil, time.Time{}, consultationsdomain.ErrSlotNotAvailable
	}

	startsAt, err := slot.StartsAt(s.schedule.Location)
	if err != nil {
		return nil, nil, time.Time{}, err
	}

	if startsAt.Before(time.Now().Add(consultationsdomain.BookingMinNotice)) {
		return nil, nil, time.Time{}, consultationsdomain.ErrSlotNotAvailable
	}

	return slot, consultant, startsAt, nil
}

// checkBookingLimit returns ErrTooManyBookings when the user already holds MaxUpcomingBookings future consultations.
func (s *Service) checkBookingLimit(ctx context.Context, userID string) error {
	count, err := s.bookingRepo.LockAndCountUpcomingBookings(ctx, userID)
	if err != nil {
		return err
	}

	if count >= consultationsdomain.MaxUpcomingBookings {
		return consultationsdomain.ErrTooManyBookings
	}

	return nil
}

// CreateBooking books the slot, stores the brief and creates the booking in one transaction; it returns the booking ID.
func (s *Service) CreateBooking(ctx context.Context, req consultationsdomain.CreateBookingRequest) (string, error) {
	req.Normalize()

	var id string
	err := s.transactor.InTransaction(ctx, func(ctx context.Context) (err error) {
		id, err = s.createBooking(ctx, &req)
		return err
	})
	if err != nil {
		return "", err
	}

	return id, nil
}

// createBooking does the writes of CreateBooking inside its transaction.
func (s *Service) createBooking(ctx context.Context, req *consultationsdomain.CreateBookingRequest) (string, error) {
	if err := s.checkBookingLimit(ctx, req.UserID); err != nil {
		return "", fmt.Errorf("service.CreateBooking: %w", err)
	}

	slot, consultant, startsAt, err := s.bookableSlot(ctx, req.SlotID)
	if err != nil {
		return "", fmt.Errorf("service.CreateBooking: %w", err)
	}

	err = s.slotRepo.ScheduleBookSlot(ctx, slot.ID, req.UserID)
	if err != nil {
		return "", fmt.Errorf("service.CreateBooking: %w", err)
	}

	brief, err := s.briefRepo.CreateBrief(ctx, req.GetBrief(slot.ID))
	if err != nil {
		return "", fmt.Errorf("service.CreateBooking: %w", err)
	}

	booking, err := s.bookingRepo.CreateBooking(ctx, req.GetBooking(brief.ID, startsAt))
	if err != nil {
		return "", fmt.Errorf("service.CreateBooking: %w", err)
	}

	if err = s.notifyCreated(ctx, booking.ID, slot, consultant, req); err != nil {
		return "", fmt.Errorf("service.CreateBooking: %w", err)
	}

	if err = s.planReminders(ctx, booking.ID, booking.UserID, consultant.ID, startsAt); err != nil {
		return "", fmt.Errorf("service.CreateBooking: %w", err)
	}

	err = s.recordActivity(ctx, booking.UserID, activitydomain.EventTypeCreate, booking.ID)
	if err != nil {
		return "", fmt.Errorf("service.CreateBooking: activity log: %w", err)
	}

	return booking.ID, nil
}

// notifyCreated emails the consultant (already loaded with the slot) about the new booking and confirms it to the client;
// inactive recipients are skipped.
func (s *Service) notifyCreated(ctx context.Context, bookingID string, slot *consultationsdomain.Slot, consultant *consultationsdomain.User, req *consultationsdomain.CreateBookingRequest) error {
	client, err := s.slotRepo.GetUserByID(ctx, req.UserID)
	if err != nil {
		return fmt.Errorf("service.notifyCreated: %w", err)
	}

	duration, err := loctime.FormatDurationMinutes(slot.DurationMinutes)
	if err != nil {
		return fmt.Errorf("service.notifyCreated: %w", err)
	}

	start, err := s.formatSlotStart(slot)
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
	if err = s.emitTo(ctx, consultant, bookingID, events.EventBookingAdminCreated, toConsultant); err != nil {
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
	if err = s.emitTo(ctx, client, bookingID, events.EventBookingUserCreated, toClient); err != nil {
		return fmt.Errorf("service.notifyCreated: %w", err)
	}

	return nil
}

// planReminders replaces the booking's pending reminders with the ones due for a consultation at startsAt, judged from now.
func (s *Service) planReminders(ctx context.Context, bookingID, clientID, consultantID string, startsAt time.Time) error {
	plans := consultationsdomain.PlanReminders(time.Now(), startsAt)
	if err := s.bookingRepo.ReplaceReminders(ctx, bookingID, clientID, consultantID, plans); err != nil {
		return fmt.Errorf("service.planReminders: %w", err)
	}

	return nil
}

// ConfirmBooking confirms a created booking and audits the admin action.
func (s *Service) ConfirmBooking(ctx context.Context, id, adminID string) error {
	return s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		_, err := s.bookingRepo.GetBookingByIDByAdmin(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.ConfirmBooking: %w", err)
		}

		err = s.bookingRepo.ConfirmBooking(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.ConfirmBooking: %w", err)
		}
		return s.auditBooking(ctx, "ConfirmBooking", auditdomain.ActionConfirmBooking, id, adminID, nil)
	})
}

// CancelBookingByUser cancels the user's own booking and frees its slot.
func (s *Service) CancelBookingByUser(ctx context.Context, id, userID string) error {
	return s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		booking, err := s.bookingRepo.GetBookingByIDByUser(ctx, id, userID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByUser: %w", err)
		}

		if booking.IsLive() && !booking.CanCancel(time.Now()) {
			return consultationsdomain.ErrCancelTooLate
		}

		err = s.bookingRepo.CancelBookingByUser(ctx, id, userID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByUser: %w", err)
		}

		if _, err = s.releaseBooking(ctx, booking, userID, cancelledByClient); err != nil {
			return fmt.Errorf("service.CancelBookingByUser: %w", err)
		}

		err = s.recordActivity(ctx, booking.UserID, activitydomain.EventTypeCancel, booking.ID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByUser: activity log: %w", err)
		}

		return nil
	})
}

// CancelBookingByAdmin cancels a booking for an admin, frees its slot and audits the action.
func (s *Service) CancelBookingByAdmin(ctx context.Context, id, adminID string) error {
	return s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		booking, err := s.bookingRepo.GetBookingByIDByAdmin(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByAdmin: %w", err)
		}

		err = s.bookingRepo.CancelBookingByAdmin(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByAdmin: %w", err)
		}

		slot, err := s.releaseBooking(ctx, booking, adminID, cancelledByConsultant)
		if err != nil {
			return fmt.Errorf("service.CancelBookingByAdmin: %w", err)
		}

		return s.auditBooking(ctx, "CancelBookingByAdmin", auditdomain.ActionCancelBooking, id, adminID, map[string]any{"slotID": slot.ID})
	})
}

// releaseBooking does what every cancellation needs after the status change: frees the slot, notifies the other party
// and drops the reminders.
func (s *Service) releaseBooking(ctx context.Context, booking *consultationsdomain.Booking, actorID string, by cancelledBy) (*consultationsdomain.Slot, error) {
	slot, err := s.freeBookedSlot(ctx, booking.SlotID, actorID)
	if err != nil {
		return nil, fmt.Errorf("service.releaseBooking: %w", err)
	}

	if err = s.notifyCancelled(ctx, booking, slot, by); err != nil {
		return nil, fmt.Errorf("service.releaseBooking: %w", err)
	}

	if err = s.bookingRepo.CancelReminders(ctx, booking.ID); err != nil {
		return nil, fmt.Errorf("service.releaseBooking: %w", err)
	}

	return slot, nil
}

// cancelledBy says who cancelled a booking; only the other party is notified.
type cancelledBy int

const (
	cancelledByClient cancelledBy = iota
	cancelledByConsultant
)

// freeBookedSlot frees the slot of a live booking; a slot that is not booked means broken data, reported as ErrBookedSlotNotBooked.
func (s *Service) freeBookedSlot(ctx context.Context, slotID, updatedBy string) (*consultationsdomain.Slot, error) {
	slot, err := s.slotRepo.FreeSlot(ctx, slotID, updatedBy)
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
func (s *Service) notifyCancelled(ctx context.Context, booking *consultationsdomain.Booking, slot *consultationsdomain.Slot, by cancelledBy) error {
	// Both parties are needed whoever cancelled: one is the recipient, the other is named in the email.
	client, err := s.slotRepo.GetUserByID(ctx, booking.UserID)
	if err != nil {
		return fmt.Errorf("service.notifyCancelled: %w", err)
	}

	consultant, err := s.slotRepo.GetUserByID(ctx, slot.ConsultantID)
	if err != nil {
		return fmt.Errorf("service.notifyCancelled: %w", err)
	}

	// The slot's duration and start time, formatted for the email text.
	duration, err := loctime.FormatDurationMinutes(slot.DurationMinutes)
	if err != nil {
		return fmt.Errorf("service.notifyCancelled: %w", err)
	}

	start, err := s.formatSlotStart(slot)
	if err != nil {
		return fmt.Errorf("service.notifyCancelled: %w", err)
	}

	// Fields shared by both emails; the rest depends on who receives it.
	payload := events.BookingCancelPayload{BookingID: booking.ID, Start: start, Duration: duration}

	// The client cancelled: the consultant gets the email, addressed by first name, with the client's full name.
	recipient, eventType := consultant, events.EventBookingAdminCancelled
	payload.ConsultantName, payload.ClientName = consultant.FirstName, stringsx.FullName(client.FirstName, client.LastName)
	if by == cancelledByConsultant {
		// The consultant cancelled: the client gets the email, with the consultant's full name.
		recipient, eventType = client, events.EventBookingUserCancelled
		payload.ConsultantName, payload.ClientName = stringsx.FullName(consultant.FirstName, consultant.LastName), client.FirstName
	}
	payload.RecipientID, payload.Email = recipient.ID, recipient.Email

	// Written to the outbox in the cancel transaction; emitTo skips an inactive (blocked or deleted) recipient.
	if err = s.emitTo(ctx, recipient, booking.ID, eventType, payload); err != nil {
		return fmt.Errorf("service.notifyCancelled: %w", err)
	}

	return nil
}

// CompleteBooking completes a confirmed booking and audits the admin action.
func (s *Service) CompleteBooking(ctx context.Context, id, adminID string) error {
	return s.finishBooking(ctx, finishAction{method: "CompleteBooking", audit: auditdomain.ActionCompleteBooking, activity: &completedEvent, finish: s.bookingRepo.CompleteBooking}, id, adminID)
}

// SetNoShowBooking marks a confirmed booking as a no-show and audits the admin action.
func (s *Service) SetNoShowBooking(ctx context.Context, id, adminID string) error {
	return s.finishBooking(ctx, finishAction{method: "SetNoShowBooking", audit: auditdomain.ActionSetNoShowBooking, finish: s.bookingRepo.SetNoShowBooking}, id, adminID)
}

var completedEvent = activitydomain.EventTypeComplete

// finishAction describes how a booking whose consultation is over gets closed.
type finishAction struct {
	method   string
	audit    auditdomain.AdminActionType
	activity *activitydomain.EventType // nil: the action is not part of the user's history
	finish   func(ctx context.Context, id, adminID string) error
}

// finishBooking closes a booking whose consultation is over with action.finish, records the activity event when the
// action has one, then audits the admin action.
func (s *Service) finishBooking(ctx context.Context, action finishAction, id, adminID string) error {
	method := action.method

	return s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		booking, err := s.bookingRepo.GetBookingByIDByAdmin(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.%s: %w", method, err)
		}

		slot, err := s.slotRepo.GetSlotByID(ctx, booking.SlotID)
		if err != nil {
			return fmt.Errorf("service.%s: %w", method, err)
		}

		end := booking.ScheduledAt.Add(time.Duration(slot.DurationMinutes) * time.Minute)
		if end.After(time.Now()) {
			return consultationsdomain.ErrConsultationNotFinished
		}

		err = action.finish(ctx, id, adminID)
		if err != nil {
			return fmt.Errorf("service.%s: %w", method, err)
		}

		if action.activity != nil {
			err = s.recordActivity(ctx, booking.UserID, *action.activity, booking.ID)
			if err != nil {
				return fmt.Errorf("service.%s: activity log: %w", method, err)
			}
		}

		return s.auditBooking(ctx, method, action.audit, id, adminID, nil)
	})
}

// auditBooking records an admin action on a booking, wrapping a failure with the calling method.
func (s *Service) auditBooking(ctx context.Context, method string, actionType auditdomain.AdminActionType, id, adminID string, details map[string]any) error {
	action := &auditdomain.AdminAction{
		AdminUserID: adminID,
		ActionType:  actionType,
		TargetType:  auditdomain.TargetBooking,
		TargetID:    id,
		Details:     details,
	}

	err := s.actionRepo.CreateAdminAction(ctx, action)
	if err != nil {
		return fmt.Errorf("service.%s: audit: %w", method, err)
	}

	return nil
}

// GetUserBookings returns a page of the user's bookings and their total.
func (s *Service) GetUserBookings(ctx context.Context, userID string, params pagination.Params) ([]*consultationsdomain.UserBooking, int, error) {
	bookings, count, err := s.bookingRepo.GetUserBookings(ctx, userID, params)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetUserBookings: %w", err)
	}

	return bookings, count, nil
}

// GetAdminBookings returns a page of bookings for admins, narrowed by the filters, and their total.
func (s *Service) GetAdminBookings(ctx context.Context, filters consultationsdomain.GetAdminBookingFilters, params pagination.Params) ([]*consultationsdomain.AdminBooking, int, error) {
	bookings, count, err := s.bookingRepo.GetAdminBookings(ctx, filters, params)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetAdminBookings: %w", err)
	}

	return bookings, count, nil
}

// AddNotesToBooking sets the admin's notes on a booking and audits the action.
func (s *Service) AddNotesToBooking(ctx context.Context, req consultationsdomain.AddBookingNotesRequest) error {
	req.Normalize()
	return s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		_, err := s.bookingRepo.GetBookingByIDByAdmin(ctx, req.BookingID, req.AdminUserID)
		if err != nil {
			return fmt.Errorf("service.AddNotesToBooking: %w", err)
		}

		err = s.bookingRepo.AddNotesToBooking(ctx, req.Notes, req.BookingID)
		if err != nil {
			return fmt.Errorf("service.AddNotesToBooking: %w", err)
		}

		return s.auditBooking(ctx, "AddNotesToBooking", auditdomain.ActionAddNotes, req.BookingID, req.AdminUserID, nil)
	})
}

// recordActivity writes a booking event to the user's activity log in the current transaction.
func (s *Service) recordActivity(ctx context.Context, userID string, event activitydomain.EventType, bookingID string) error {
	return s.activityLog.InsertLog(ctx, &userID, string(event), string(activitydomain.ResourceTypeBooking), bookingID, nil)
}
