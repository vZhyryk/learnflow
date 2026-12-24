package consultationsservice

import (
	"context"
	"fmt"
	activitydomain "learnflow_backend/internal/activity/domain"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/stringsx"
	loctime "learnflow_backend/internal/infrastructure/time"
	"time"
)

// checkReschedulable refuses a booking that is no longer live, one that is too close to its start, and a move to the slot it already holds.
func checkReschedulable(booking *consultationsdomain.Booking, newSlotID string) error {
	if !booking.IsLive() {
		return consultationsdomain.ErrBookingNotReschedulable
	}

	if !booking.CanReschedule(time.Now()) {
		return consultationsdomain.ErrRescheduleTooLate
	}

	if booking.SlotID == newSlotID {
		return consultationsdomain.ErrSameSlot
	}

	return nil
}

// RescheduleBooking moves the user's own booking to another free slot, at least RescheduleMinNotice before it starts.
func (s *Service) RescheduleBooking(ctx context.Context, req consultationsdomain.RescheduleBookingRequest) error {
	return s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		booking, err := s.bookingRepo.GetBookingByIDByUser(ctx, req.BookingID, req.UserID)
		if err != nil {
			return fmt.Errorf("service.RescheduleBooking: %w", err)
		}

		err = checkReschedulable(booking, req.SlotID)
		if err != nil {
			return err
		}

		slot, consultant, startsAt, err := s.bookableSlot(ctx, req.SlotID)
		if err != nil {
			return fmt.Errorf("service.RescheduleBooking: %w", err)
		}

		freeSlot, err := s.moveBooking(ctx, booking, slot, startsAt)
		if err != nil {
			return fmt.Errorf("service.RescheduleBooking: %w", err)
		}

		if err = s.notifyRescheduled(ctx, booking, freeSlot, slot, consultant); err != nil {
			return fmt.Errorf("service.RescheduleBooking: %w", err)
		}

		if err = s.planReminders(ctx, booking.ID, booking.UserID, consultant.ID, startsAt); err != nil {
			return fmt.Errorf("service.RescheduleBooking: %w", err)
		}

		err = s.recordActivity(ctx, booking.UserID, activitydomain.EventTypeUpdate, booking.ID)
		if err != nil {
			return fmt.Errorf("service.RescheduleBooking: activity log: %w", err)
		}

		return nil
	})
}

// moveBooking moves the brief and the booking onto the new slot, books it and frees the old slot, which it returns.
// Rows are locked in the project-wide order booking → brief → slot (the booking was locked when it was loaded).
func (s *Service) moveBooking(ctx context.Context, booking *consultationsdomain.Booking, slot *consultationsdomain.Slot, startsAt time.Time) (*consultationsdomain.Slot, error) {
	// Both slots are locked in ID order, as the admin bulk update does, so the two cannot deadlock.
	if _, err := s.slotRepo.GetSlotsByIDsForUpdate(ctx, []string{booking.SlotID, slot.ID}); err != nil {
		return nil, fmt.Errorf("service.moveBooking: lock slots: %w", err)
	}

	if err := s.briefRepo.UpdateSlotBrief(ctx, booking.BriefID, booking.UserID, slot.ID); err != nil {
		return nil, fmt.Errorf("service.moveBooking: %w", err)
	}

	if err := s.slotRepo.ScheduleBookSlot(ctx, slot.ID, booking.UserID); err != nil {
		return nil, fmt.Errorf("service.moveBooking: %w", err)
	}

	if err := s.bookingRepo.UpdateBookingSlot(ctx, booking.ID, slot.ID, startsAt); err != nil {
		return nil, fmt.Errorf("service.moveBooking: %w", err)
	}

	freeSlot, err := s.freeBookedSlot(ctx, booking.SlotID, booking.UserID)
	if err != nil {
		return nil, fmt.Errorf("service.moveBooking: %w", err)
	}

	return freeSlot, nil
}

// notifyRescheduled emits the consultant and client notifications, plus one to the previous consultant when it changed.
// An inactive (blocked or deleted) recipient is skipped, so a notification never blocks the move itself.
func (s *Service) notifyRescheduled(ctx context.Context, booking *consultationsdomain.Booking, freeSlot, slot *consultationsdomain.Slot, admin *consultationsdomain.User) error {
	client, err := s.slotRepo.GetUserByID(ctx, booking.UserID)
	if err != nil {
		return fmt.Errorf("service.notifyRescheduled: %w", err)
	}

	adminPayload, clientPayload, err := s.generatePayloads(client, admin, booking.ID, freeSlot, slot)
	if err != nil {
		return fmt.Errorf("service.notifyRescheduled: %w", err)
	}
	adminPayload.RescheduledAt = time.Now().UTC().Format(time.RFC3339Nano)
	clientPayload.RescheduledAt = adminPayload.RescheduledAt

	if err = s.emitTo(ctx, admin, booking.ID, events.EventBookingAdminRescheduled, adminPayload); err != nil {
		return fmt.Errorf("service.notifyRescheduled: %w", err)
	}

	if slot.ConsultantID != freeSlot.ConsultantID {
		previous := events.BookingRescheduleChangedPayload{
			RecipientID:   freeSlot.ConsultantID,
			BookingID:     booking.ID,
			ClientName:    adminPayload.ClientName,
			OldStart:      adminPayload.OldStart,
			Duration:      adminPayload.Duration,
			RescheduledAt: adminPayload.RescheduledAt,
		}
		if err = s.informPrevConsultant(ctx, previous); err != nil {
			return fmt.Errorf("service.notifyRescheduled: %w", err)
		}
	}

	if err = s.emitTo(ctx, client, booking.ID, events.EventBookingUserRescheduled, clientPayload); err != nil {
		return fmt.Errorf("service.notifyRescheduled: %w", err)
	}

	return nil
}

// emitTo writes a booking notification for recipient, or nothing when the recipient's account is inactive.
func (s *Service) emitTo(ctx context.Context, recipient *consultationsdomain.User, bookingID string, eventType events.EventType, payload any) error {
	if !recipient.Active {
		return nil
	}

	if err := s.outbox.Emit(ctx, events.AggregationTypeBooking, bookingID, eventType, payload); err != nil {
		return fmt.Errorf("service.emitTo: %w", err)
	}

	return nil
}

func (s *Service) generatePayloads(client, admin *consultationsdomain.User, bookingID string, freeSlot, newSlot *consultationsdomain.Slot) (*events.BookingRescheduleAdminPayload, *events.BookingRescheduleUserPayload, error) {
	duration, err := loctime.FormatDurationMinutes(newSlot.DurationMinutes)
	if err != nil {
		return nil, nil, fmt.Errorf("service.generatePayloads: %w", err)
	}

	oldStart, err := s.formatSlotStart(freeSlot)
	if err != nil {
		return nil, nil, fmt.Errorf("service.generatePayloads: %w", err)
	}

	newStart, err := s.formatSlotStart(newSlot)
	if err != nil {
		return nil, nil, fmt.Errorf("service.generatePayloads: %w", err)
	}

	return &events.BookingRescheduleAdminPayload{
			RecipientID:    admin.ID,
			BookingID:      bookingID,
			ConsultantName: admin.FirstName,
			ClientName:     stringsx.FullName(client.FirstName, client.LastName),
			OldStart:       oldStart,
			NewStart:       newStart,
			Duration:       duration,
			Email:          admin.Email,
		}, &events.BookingRescheduleUserPayload{
			RecipientID:    client.ID,
			BookingID:      bookingID,
			ConsultantName: stringsx.FullName(admin.FirstName, admin.LastName),
			ClientName:     client.FirstName,
			OldStart:       oldStart,
			NewStart:       newStart,
			Duration:       duration,
			Email:          client.Email,
		}, nil
}

// formatSlotStart renders the slot start in the schedule's time zone, e.g. "2031-05-01 09:00 (Europe/Warsaw)".
func (s *Service) formatSlotStart(slot *consultationsdomain.Slot) (string, error) {
	startsAt, err := slot.StartsAt(s.schedule.Location)
	if err != nil {
		return "", fmt.Errorf("service.formatSlotStart: %w", err)
	}

	return loctime.FormatForEmail(startsAt, s.schedule.Location), nil
}

// informPrevConsultant tells the consultant whose slot was freed; payload carries everything but the recipient's name and email.
func (s *Service) informPrevConsultant(ctx context.Context, payload events.BookingRescheduleChangedPayload) error {
	freedConsultant, err := s.slotRepo.GetUserByID(ctx, payload.RecipientID)
	if err != nil {
		return fmt.Errorf("service.informPrevConsultant: %w", err)
	}

	payload.ConsultantName, payload.Email = freedConsultant.FirstName, freedConsultant.Email
	if err = s.emitTo(ctx, freedConsultant, payload.BookingID, events.EventBookingChangedRescheduled, payload); err != nil {
		return fmt.Errorf("service.informPrevConsultant: %w", err)
	}

	return nil
}
