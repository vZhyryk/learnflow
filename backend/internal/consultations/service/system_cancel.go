package consultationsservice

import (
	"context"
	"fmt"
	activitydomain "learnflow_backend/internal/activity/domain"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"time"
)

// CancelBookingsOfUser cancels every upcoming booking of a user who can no longer take part, as client or consultant.
// It must run inside the caller's transaction, after the account change, so the user is not emailed.
func (s *Service) CancelBookingsOfUser(ctx context.Context, userID string) error {
	bookings, err := s.bookingRepo.GetUpcomingBookingsOfUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("service.CancelBookingsOfUser: %w", err)
	}

	for _, booking := range bookings {
		by := cancelledByConsultant
		if booking.UserID == userID {
			by = cancelledByClient
		}

		if err = s.cancelBySystem(ctx, booking, by); err != nil {
			return fmt.Errorf("service.CancelBookingsOfUser: %w", err)
		}
	}

	return nil
}

// ExpireUnconfirmedBookings releases the slots of bookings nobody confirmed within UnconfirmedBookingTTL.
func (s *Service) ExpireUnconfirmedBookings(ctx context.Context) error {
	return s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		bookings, err := s.bookingRepo.GetUnconfirmedBookings(ctx, time.Now().Add(-consultationsdomain.UnconfirmedBookingTTL))
		if err != nil {
			return fmt.Errorf("service.ExpireUnconfirmedBookings: %w", err)
		}

		for _, booking := range bookings {
			if err = s.cancelBySystem(ctx, booking, cancelledByConsultant); err != nil {
				return fmt.Errorf("service.ExpireUnconfirmedBookings: %w", err)
			}
		}

		return nil
	})
}

func (s *Service) cancelBySystem(ctx context.Context, booking *consultationsdomain.Booking, by cancelledBy) error {
	if err := s.bookingRepo.CancelBooking(ctx, booking.ID); err != nil {
		return fmt.Errorf("service.cancelBySystem: booking %s: %w", booking.ID, err)
	}

	if _, err := s.releaseBooking(ctx, booking, booking.UserID, by); err != nil {
		return fmt.Errorf("service.cancelBySystem: booking %s: %w", booking.ID, err)
	}

	if err := s.recordActivity(ctx, booking.UserID, activitydomain.EventTypeCancel, booking.ID); err != nil {
		return fmt.Errorf("service.cancelBySystem: activity log: %w", err)
	}

	return nil
}
