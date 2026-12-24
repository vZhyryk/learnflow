package consultationshttp

import (
	"net/http"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/infrastructure/logger"

	"github.com/justinas/alice"
)

// Handler wires HTTP routes for the consultations module.
type Handler struct {
	svc        consultationsdomain.Service
	jsonLogger *logger.Logger
}

// NewHTTPHandler returns a new Handler for the consultations module.
func NewHTTPHandler(svc consultationsdomain.Service, jsonLogger *logger.Logger) *Handler {
	return &Handler{
		svc:        svc,
		jsonLogger: jsonLogger,
	}
}

// RegisterRoutes registers all consultations HTTP routes on the given mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux, staticChain, adminChain, onlyAdminChain alice.Chain) {
	mux.Handle("GET /v1/consultations/consultants", staticChain.ThenFunc(h.getConsultants))
	mux.Handle("GET /v1/consultations/slots", staticChain.ThenFunc(h.getAvailableSlots))
	mux.Handle("GET /v1/admin/consultations/slots", adminChain.ThenFunc(h.getAllSlots))
	mux.Handle("PATCH /v1/admin/consultations/slots", adminChain.ThenFunc(h.updateSlots))

	mux.Handle("PATCH /v1/consultations/briefs/{id}", staticChain.ThenFunc(h.updateBrief))
	mux.Handle("POST /v1/admin/consultations/briefs/{id}/notes", adminChain.ThenFunc(h.addNotesToBrief))

	mux.Handle("POST /v1/consultations/bookings", staticChain.ThenFunc(h.createBooking))
	mux.Handle("PATCH /v1/consultations/bookings/{id}", staticChain.ThenFunc(h.rescheduleBooking))
	mux.Handle("PUT /v1/consultations/bookings/{id}/confirm", onlyAdminChain.ThenFunc(h.confirmBooking))
	mux.Handle("PUT /v1/consultations/bookings/{id}/cancel", staticChain.ThenFunc(h.cancelBookingByUser))
	mux.Handle("PUT /v1/admin/consultations/bookings/{id}/cancel", onlyAdminChain.ThenFunc(h.cancelBookingByAdmin))
	mux.Handle("PUT /v1/consultations/bookings/{id}/complete", onlyAdminChain.ThenFunc(h.completeBooking))
	mux.Handle("PUT /v1/consultations/bookings/{id}/no_show", onlyAdminChain.ThenFunc(h.setNoShowBooking))
	mux.Handle("GET /v1/consultations/bookings", staticChain.ThenFunc(h.getUserBookings))
	mux.Handle("POST /v1/admin/consultations/bookings", adminChain.ThenFunc(h.listAdminBookings(true)))
	mux.Handle("POST /v1/admin/consultations/bookings/all", onlyAdminChain.ThenFunc(h.listAdminBookings(false)))
	mux.Handle("POST /v1/admin/consultations/bookings/{id}/notes", adminChain.ThenFunc(h.addNotesToBooking))
}
