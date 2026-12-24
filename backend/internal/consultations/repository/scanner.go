package consultationsrepository

import (
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/repository"
)

func scanSlot(row repository.RowScanner) (*consultationsdomain.Slot, error) {
	slot := &consultationsdomain.Slot{}
	err := row.Scan(
		&slot.ID,
		&slot.ConsultantID,
		&slot.Date,
		&slot.StartTime,
		&slot.DurationMinutes,
		&slot.Status,
		&slot.UpdatedBy,
		&slot.CreatedAt,
		&slot.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	return slot, nil
}

func scanAdminSlot(row repository.RowScanner) (*consultationsdomain.Slot, error) {
	slot := &consultationsdomain.Slot{}
	var briefID, userID *string
	err := row.Scan(
		&slot.ID,
		&slot.ConsultantID,
		&slot.Date,
		&slot.StartTime,
		&slot.DurationMinutes,
		&slot.Status,
		&slot.UpdatedBy,
		&slot.CreatedAt,
		&slot.UpdatedAt,
		&briefID,
		&userID,
	)
	if err != nil {
		return nil, err
	}

	if briefID != nil && userID != nil {
		slot.Booking = &consultationsdomain.SlotBooking{BriefID: *briefID, UserID: *userID}
	}

	return slot, nil
}

func scanPublicSlot(row repository.RowScanner) (*consultationsdomain.PublicSlot, error) {
	slot := &consultationsdomain.PublicSlot{}
	err := row.Scan(
		&slot.ID,
		&slot.ConsultantID,
		&slot.Date,
		&slot.StartTime,
		&slot.DurationMinutes,
		&slot.Status,
	)
	if err != nil {
		return nil, err
	}

	return slot, nil
}

// scanConsultant reads the public consultant columns of getConsultantsSQL, without the email.
func scanConsultant(row repository.RowScanner) (*consultationsdomain.User, error) {
	user := &consultationsdomain.User{}
	err := row.Scan(&user.ID, &user.FirstName, &user.LastName, &user.AvatarURL, &user.Bio)
	if err != nil {
		return nil, err
	}

	return user, nil
}

// scanUser reads the columns of getUserByIDSQL, including the email used for notifications.
func scanUser(row repository.RowScanner) (*consultationsdomain.User, error) {
	user := &consultationsdomain.User{}
	err := row.Scan(
		&user.ID,
		&user.FirstName,
		&user.LastName,
		&user.AvatarURL,
		&user.Bio,
		&user.Email,
		&user.Active,
		&user.Admin,
	)
	if err != nil {
		return nil, err
	}

	return user, nil
}

func scanBrief(row repository.RowScanner) (*consultationsdomain.Brief, error) {
	brief := &consultationsdomain.Brief{}
	err := row.Scan(
		&brief.ID,
		&brief.UserID,
		&brief.SlotID,
		&brief.GoalType,
		&brief.Goal,
		&brief.Context,
		&brief.ReviewNotes,
		&brief.CreatedAt,
		&brief.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	return brief, nil
}

func scanBooking(row repository.RowScanner) (*consultationsdomain.Booking, error) {
	booking := &consultationsdomain.Booking{}
	err := row.Scan(
		&booking.ID,
		&booking.BriefID,
		&booking.UserID,
		&booking.SlotID,
		&booking.PaymentID,
		&booking.Status,
		&booking.ScheduledAt,
		&booking.ConfirmedAt,
		&booking.CancelledAt,
		&booking.CompletedAt,
		&booking.HandledByUserID,
		&booking.Notes,
		&booking.CreatedAt,
		&booking.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	return booking, nil
}

func scanUserBooking(row repository.RowScanner) (*consultationsdomain.UserBooking, error) {
	booking := &consultationsdomain.UserBooking{}
	err := row.Scan(
		&booking.ID,
		&booking.Status,
		&booking.ScheduledAt,
		&booking.ConfirmedAt,
		&booking.CreatedAt,
		&booking.GoalType,
		&booking.Goal,
		&booking.Context,
		&booking.Date,
		&booking.StartTime,
		&booking.DurationMinutes,
		&booking.ConsultantFirstName,
		&booking.ConsultantLastName,
		&booking.ConsultantAvatarURL,
		&booking.ConsultantPhoneNumber,
		&booking.ConsultantEmail,
	)
	if err != nil {
		return nil, err
	}

	return booking, nil
}

func scanAdminBooking(row repository.RowScanner) (*consultationsdomain.AdminBooking, error) {
	booking := &consultationsdomain.AdminBooking{}
	err := row.Scan(
		&booking.ID,
		&booking.Status,
		&booking.ScheduledAt,
		&booking.ConfirmedAt,
		&booking.CreatedAt,
		&booking.GoalType,
		&booking.Goal,
		&booking.Context,
		&booking.Date,
		&booking.StartTime,
		&booking.DurationMinutes,
		&booking.BookingNotes,
		&booking.BriefNotes,
		&booking.UserFirstName,
		&booking.UserLastName,
		&booking.UserBirthDate,
		&booking.UserAvatarURL,
		&booking.UserPhoneNumber,
		&booking.UserEmail,
	)
	if err != nil {
		return nil, err
	}

	return booking, nil
}
