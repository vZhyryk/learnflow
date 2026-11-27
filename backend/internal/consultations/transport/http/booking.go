package consultationshttp

import (
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/infrastructure/helpers"
	appcontext "learnflow_backend/internal/shared/context"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/validator"
	"net/http"
)

// bookingIDFromPath reads the {id} path value; it answers 400 and returns false when it is not a UUID.
func (h *Handler) bookingIDFromPath(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !validator.IsValidUUID(id) {
		h.handleBadRequest(w, r, consultationsdomain.ErrInvalidBookingID)
		return "", false
	}

	return id, true
}

func (h *Handler) createBooking(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)

	var req consultationsdomain.CreateBookingRequest
	if !helpers.DecodeAndValidate(w, r, h.jsonLogger, &req, func() {
		req.UserID = user.ID
	}) {
		return
	}

	id, err := h.svc.CreateBooking(ctx, req)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSONStatus(w, r, http.StatusCreated, helpers.Envelope{"result": "the booking was successfully created", "id": id})
}

func (h *Handler) rescheduleBooking(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)
	bookingID, ok := h.bookingIDFromPath(w, r)
	if !ok {
		return
	}

	var req consultationsdomain.RescheduleBookingRequest
	if !helpers.DecodeAndValidate(w, r, h.jsonLogger, &req, func() {
		req.UserID = user.ID
		req.BookingID = bookingID
	}) {
		return
	}

	err := h.svc.RescheduleBooking(ctx, req)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSON(w, r, helpers.Envelope{"result": "the booking was successfully rescheduled"})
}

func (h *Handler) confirmBooking(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)
	bookingID, ok := h.bookingIDFromPath(w, r)
	if !ok {
		return
	}

	err := h.svc.ConfirmBooking(ctx, bookingID, user.ID)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSON(w, r, helpers.Envelope{"result": "the booking was successfully confirmed"})
}

func (h *Handler) cancelBookingByUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)
	bookingID, ok := h.bookingIDFromPath(w, r)
	if !ok {
		return
	}

	err := h.svc.CancelBookingByUser(ctx, bookingID, user.ID)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSON(w, r, helpers.Envelope{"result": "the booking was successfully cancelled"})
}

func (h *Handler) cancelBookingByAdmin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)
	bookingID, ok := h.bookingIDFromPath(w, r)
	if !ok {
		return
	}

	err := h.svc.CancelBookingByAdmin(ctx, bookingID, user.ID)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSON(w, r, helpers.Envelope{"result": "the booking was successfully cancelled"})
}

func (h *Handler) completeBooking(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)
	bookingID, ok := h.bookingIDFromPath(w, r)
	if !ok {
		return
	}

	err := h.svc.CompleteBooking(ctx, bookingID, user.ID)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSON(w, r, helpers.Envelope{"result": "the booking was successfully completed"})
}

func (h *Handler) setNoShowBooking(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)
	bookingID, ok := h.bookingIDFromPath(w, r)
	if !ok {
		return
	}

	err := h.svc.SetNoShowBooking(ctx, bookingID, user.ID)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSON(w, r, helpers.Envelope{"result": "the booking status was successfully changed on no_show"})
}

func (h *Handler) getUserBookings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)

	bookings, count, err := h.svc.GetUserBookings(ctx, user.ID, pagination.ParsePaginationParams(r))
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSON(w, r, helpers.Envelope{"result": bookings, "count": count})
}

// listAdminBookings serves the admin booking list; ownOnly pins it to the session admin's slots,
// otherwise an optional consultant_id in the body narrows it to one consultant.
func (h *Handler) listAdminBookings(ownOnly bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()

		var req consultationsdomain.GetAdminBookingFilters
		if !helpers.DecodeAndValidate(w, r, h.jsonLogger, &req, func() {
			if ownOnly {
				user := appcontext.MustUserFromContext(ctx)
				req.ConsultantID = &user.ID
			}
		}) {
			return
		}

		bookings, count, err := h.svc.GetAdminBookings(ctx, req, pagination.ParsePaginationParams(r))
		if err != nil {
			h.handleErrorResponse(w, r, err)
			return
		}

		h.writeJSON(w, r, helpers.Envelope{"result": bookings, "count": count})
	}
}

func (h *Handler) addNotesToBooking(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)
	bookingID := r.PathValue("id")

	var req consultationsdomain.AddBookingNotesRequest
	if !helpers.DecodeAndValidate(w, r, h.jsonLogger, &req, func() {
		req.AdminUserID = user.ID
		req.BookingID = bookingID
	}) {
		return
	}

	err := h.svc.AddNotesToBooking(ctx, req)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSON(w, r, helpers.Envelope{"result": "the booking notes were successfully updated"})
}
