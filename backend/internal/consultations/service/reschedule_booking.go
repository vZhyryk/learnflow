package consultationservice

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

		slot, startsAt, err := srv.bookableSlot(ctx, req.SlotID)
		if err != nil {
			return fmt.Errorf("service.RescheduleBooking: %w", err)
		}

		freeSlot, err := srv.moveBooking(ctx, booking, slot, startsAt)
		if err != nil {
			return fmt.Errorf("service.RescheduleBooking: %w", err)
		}

		err = srv.recordActivity(ctx, booking.UserID, activitydomain.EventTypeUpdate, booking.ID)
		if err != nil {
			return fmt.Errorf("service.RescheduleBooking: activity log: %w", err)
		}

		if err = srv.notifyRescheduled(ctx, booking, freeSlot, slot); err != nil {
			return fmt.Errorf("service.RescheduleBooking: %w", err)
		}

		return nil
	})
}

// moveBooking books the new slot, moves the brief and the booking onto it and frees the old slot, which it returns.
func (srv *Service) moveBooking(ctx context.Context, booking *consultationsdomain.Booking, slot *consultationsdomain.Slot, startsAt time.Time) (*consultationsdomain.Slot, error) {
	if err := srv.slotRepo.ScheduleBookSlot(ctx, slot.ID, booking.UserID); err != nil {
		return nil, fmt.Errorf("service.moveBooking: %w", err)
	}

	if err := srv.briefRepo.UpdateSlotBrief(ctx, booking.BriefID, booking.UserID, slot.ID); err != nil {
		return nil, fmt.Errorf("service.moveBooking: %w", err)
	}

	if err := srv.bookingRepo.UpdateBookingSlot(ctx, booking.ID, slot.ID, startsAt); err != nil {
		return nil, fmt.Errorf("service.moveBooking: %w", err)
	}

	freeSlot, err := srv.freeBookedSlot(ctx, booking.SlotID, booking.UserID)
	if err != nil {
		return nil, fmt.Errorf("service.moveBooking: %w", err)
	}

	return freeSlot, nil
}

// notifyRescheduled emits the consultant and client notifications, plus one to the previous consultant when it changed.
// An inactive (blocked or deleted) recipient is skipped, so a notification never blocks the move itself.
func (srv *Service) notifyRescheduled(ctx context.Context, booking *consultationsdomain.Booking, freeSlot, slot *consultationsdomain.Slot) error {
	client, err := srv.slotRepo.GetUserByID(ctx, booking.UserID)
	if err != nil {
		return fmt.Errorf("service.notifyRescheduled: %w", err)
	}

	admin, err := srv.slotRepo.GetUserByID(ctx, slot.ConsultantID)
	if err != nil {
		return fmt.Errorf("service.notifyRescheduled: %w", err)
	}

	adminPayload, clientPayload, err := srv.generatePayloads(client, admin, booking.ID, freeSlot, slot)
	if err != nil {
		return fmt.Errorf("service.notifyRescheduled: %w", err)
	}

	if err = srv.emitTo(ctx, admin, booking.ID, events.EventBookingAdminRescheduled, adminPayload); err != nil {
		return fmt.Errorf("service.notifyRescheduled: %w", err)
	}

	if slot.ConsultantID != freeSlot.ConsultantID {
		if err = srv.informPrevConsultant(ctx, freeSlot.ConsultantID, adminPayload.ClientName, adminPayload.OldStart, adminPayload.Duration, booking.ID); err != nil {
			return fmt.Errorf("service.notifyRescheduled: %w", err)
		}
	}

	if err = srv.emitTo(ctx, client, booking.ID, events.EventBookingUserRescheduled, clientPayload); err != nil {
		return fmt.Errorf("service.notifyRescheduled: %w", err)
	}

	return nil
}

// emitTo writes a booking notification for recipient, or nothing when the recipient's account is inactive.
func (srv *Service) emitTo(ctx context.Context, recipient *consultationsdomain.User, bookingID string, eventType events.EventType, payload any) error {
	if !recipient.Active {
		return nil
	}

	if err := srv.outbox.Emit(ctx, events.AggregationTypeBooking, bookingID, eventType, payload); err != nil {
		return fmt.Errorf("service.emitTo: %w", err)
	}

	return nil
}

func (srv *Service) generatePayloads(client, admin *consultationsdomain.User, bookingID string, freeSlot, newSlot *consultationsdomain.Slot) (*events.BookingRescheduleAdminPayload, *events.BookingRescheduleUserPayload, error) {
	duration, err := loctime.FormatDurationMinutes(freeSlot.DurationMinutes)
	if err != nil {
		return nil, nil, fmt.Errorf("service.generatePayloads: %w", err)
	}

	oldStart, err := srv.formatSlotStart(freeSlot)
	if err != nil {
		return nil, nil, fmt.Errorf("service.generatePayloads: %w", err)
	}

	newStart, err := srv.formatSlotStart(newSlot)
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
func (srv *Service) formatSlotStart(slot *consultationsdomain.Slot) (string, error) {
	startsAt, err := slot.StartsAt(srv.schedule.Location)
	if err != nil {
		return "", fmt.Errorf("service.formatSlotStart: %w", err)
	}

	return loctime.FormatForEmail(startsAt, srv.schedule.Location), nil
}

func (srv *Service) informPrevConsultant(ctx context.Context, consultantID, clientName, oldStart, duration, bookingID string) error {
	freedConsultant, err := srv.slotRepo.GetUserByID(ctx, consultantID)
	if err != nil {
		return fmt.Errorf("service.informPrevConsultant: %w", err)
	}

	if err = srv.emitTo(ctx, freedConsultant, bookingID, events.EventBookingChangedRescheduled, events.BookingRescheduleChangedPayload{
		RecipientID:    freedConsultant.ID,
		BookingID:      bookingID,
		ConsultantName: freedConsultant.FirstName,
		ClientName:     clientName,
		OldStart:       oldStart,
		Duration:       duration,
		Email:          freedConsultant.Email,
	}); err != nil {
		return fmt.Errorf("service.informPrevConsultant: %w", err)
	}
	return nil
}
