package consultationshttp

import (
	"errors"
	"fmt"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/infrastructure/helpers"
	appcontext "learnflow_backend/internal/shared/context"
	"net/http"
)

func (h *Handler) handleErrorResponse(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, consultationsdomain.ErrSlotNotFound):
		h.handleErrorRespond(r, "slot_not_found", func() error {
			return helpers.NotFoundResponse(w)
		})

	case errors.Is(err, consultationsdomain.ErrSlotNotAvailable):
		h.handleErrorRespond(r, "slot_not_available", func() error {
			return helpers.ErrorResponse(w, http.StatusConflict, consultationsdomain.ErrSlotNotAvailable.Error())
		})

	case errors.Is(err, consultationsdomain.ErrBriefNotFound):
		h.handleErrorRespond(r, "brief_not_found", func() error {
			return helpers.NotFoundResponse(w)
		})

	case errors.Is(err, consultationsdomain.ErrBookingNotFound):
		h.handleErrorRespond(r, "booking_not_found", func() error {
			return helpers.NotFoundResponse(w)
		})

	case errors.Is(err, consultationsdomain.ErrUserNotFound):
		h.handleErrorRespond(r, "user_not_found", func() error {
			return helpers.NotFoundResponse(w)
		})

	case errors.Is(err, consultationsdomain.ErrRescheduleTooLate),
		errors.Is(err, consultationsdomain.ErrCancelTooLate),
		errors.Is(err, consultationsdomain.ErrBookingNotReschedulable):
		h.handleErrorRespond(r, tooLateLabel(err), func() error {
			return helpers.ErrorResponse(w, http.StatusConflict, helpers.RootError(err).Error())
		})

	case errors.Is(err, consultationsdomain.ErrCanceledBooking),
		errors.Is(err, consultationsdomain.ErrBookingNotEditable),
		errors.Is(err, consultationsdomain.ErrBookingInvalidState),
		errors.Is(err, consultationsdomain.ErrBriefIsUsed),
		errors.Is(err, consultationsdomain.ErrTooManyBookings):
		h.handleErrorRespond(r, "booking_conflict", func() error {
			return helpers.ErrorResponse(w, http.StatusConflict, helpers.RootError(err).Error())
		})

	case errors.Is(err, consultationsdomain.ErrConsultationNotFinished):
		h.handleErrorRespond(r, "consultation_not_finished", func() error {
			return helpers.ErrorResponse(w, http.StatusConflict, helpers.RootError(err).Error())
		})

	case errors.Is(err, consultationsdomain.ErrInvalidSlotStatus),
		errors.Is(err, consultationsdomain.ErrInvalidSlotID),
		errors.Is(err, consultationsdomain.ErrDuplicateSlotID),
		errors.Is(err, consultationsdomain.ErrEmptySlotUpdate),
		errors.Is(err, consultationsdomain.ErrTooManySlots),
		errors.Is(err, consultationsdomain.ErrInvalidConsultant),
		errors.Is(err, consultationsdomain.ErrInvalidDateRange),
		errors.Is(err, consultationsdomain.ErrDateRangeTooLong),
		errors.Is(err, consultationsdomain.ErrInvalidBriefID),
		errors.Is(err, consultationsdomain.ErrInvalidGoalType),
		errors.Is(err, consultationsdomain.ErrInvalidGoal),
		errors.Is(err, consultationsdomain.ErrInvalidContext),
		errors.Is(err, consultationsdomain.ErrInvalidReviewNotes),
		errors.Is(err, consultationsdomain.ErrInvalidBookingID),
		errors.Is(err, consultationsdomain.ErrSameSlot):

		h.handleErrorRespond(r, "validation_error", func() error {
			return helpers.ErrorResponse(w, http.StatusUnprocessableEntity, helpers.RootError(err).Error())
		})

	default:
		h.jsonLogger.Error(err, map[string]any{
			"path":       r.URL.Path,
			"ip":         appcontext.IPAddressFromContext(r.Context()),
			"error_type": fmt.Sprintf("%T", err),
		})
		h.handleErrorRespond(r, "server_error_response_write", func() error {
			return helpers.ServerErrorResponse(w)
		})
	}
}

// handleBadRequest answers 400 for malformed client input read at the edge (path id, query); body errors use DecodeAndValidate.
func (h *Handler) handleBadRequest(w http.ResponseWriter, r *http.Request, err error) {
	h.handleErrorRespond(r, "bad_request", func() error {
		return helpers.BadRequestResponse(w, err)
	})
}

// handleErrorRespond runs fn and logs (never returns) a failure to write the response —
// by this point the handler has nothing left to do about it.
func (h *Handler) handleErrorRespond(r *http.Request, caseName string, fn func() error) {
	helpers.LogRespondError(h.jsonLogger, r, caseName, nil, fn)
}

// tooLateLabel names a refused cancellation apart from a refused reschedule in the logs.
func tooLateLabel(err error) string {
	if errors.Is(err, consultationsdomain.ErrCancelTooLate) {
		return "booking_cancel_too_late"
	}

	return "booking_not_reschedulable"
}
