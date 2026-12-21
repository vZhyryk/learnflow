package notificationshttp

import (
	"net/http"

	"learnflow_backend/internal/infrastructure/logger"
	notificationsdomain "learnflow_backend/internal/notifications/domain"

	"github.com/justinas/alice"
)

// Handler wires HTTP routes for the notifications module.
type Handler struct {
	svc        notificationsdomain.Service
	jsonLogger *logger.Logger
}

// NewHTTPHandler returns a new Handler for the notifications module.
func NewHTTPHandler(svc notificationsdomain.Service, jsonLogger *logger.Logger) *Handler {
	return &Handler{svc: svc, jsonLogger: jsonLogger}
}

// RegisterRoutes registers all notification HTTP routes on the given mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux, authChain alice.Chain) {
	mux.Handle("GET /api/v1/notifications", authChain.ThenFunc(h.getInbox))
	mux.Handle("PATCH /api/v1/notifications/read", authChain.ThenFunc(h.markAllRead))
	mux.Handle("PATCH /api/v1/notifications/{id}/read", authChain.ThenFunc(h.markRead))
}
