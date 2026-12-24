package progresshttp

import (
	"net/http"

	"learnflow_backend/internal/infrastructure/logger"
	progressdomain "learnflow_backend/internal/progress/domain"

	"github.com/justinas/alice"
)

// Handler wires HTTP routes for the progress module.
type Handler struct {
	svc        progressdomain.Service
	jsonLogger *logger.Logger
}

// NewHTTPHandler returns a new Handler for the progress module.
func NewHTTPHandler(svc progressdomain.Service, jsonLogger *logger.Logger) *Handler {
	return &Handler{svc: svc, jsonLogger: jsonLogger}
}

// RegisterRoutes registers the progress routes: userChain for the signed-in user, adminChain for admins and subadmins.
func (h *Handler) RegisterRoutes(mux *http.ServeMux, userChain, adminChain alice.Chain) {
	mux.Handle("POST /api/v1/content/{id}/complete", userChain.ThenFunc(h.completeContent))
	mux.Handle("GET /api/v1/users/courses", userChain.ThenFunc(h.listMyCourses))
	mux.Handle("GET /api/v1/users/courses/{slug}", userChain.ThenFunc(h.getMyCourse))
	mux.Handle("GET /api/v1/admin/users/{id}/progress", adminChain.ThenFunc(h.getUserProgress))
}
