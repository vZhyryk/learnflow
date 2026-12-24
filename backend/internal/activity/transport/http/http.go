package activityhttp

import (
	"net/http"

	activitydomain "learnflow_backend/internal/activity/domain"
	"learnflow_backend/internal/infrastructure/logger"

	"github.com/justinas/alice"
)

// Handler wires HTTP routes for the activity module.
type Handler struct {
	svc        activitydomain.Service
	jsonLogger *logger.Logger
}

// NewHTTPHandler returns a new Handler for the activity module.
func NewHTTPHandler(svc activitydomain.Service, jsonLogger *logger.Logger) *Handler {
	return &Handler{svc: svc, jsonLogger: jsonLogger}
}

// RegisterRoutes registers all activity HTTP routes on the given mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux, authChain alice.Chain) {
	mux.Handle("GET /api/v1/history", authChain.ThenFunc(h.getUserHistory))
}
