// Package supporthttp is the REST transport of the support chat.
package supporthttp

import (
	"net/http"

	"learnflow_backend/internal/infrastructure/logger"
	supportdomain "learnflow_backend/internal/support/domain"

	"github.com/justinas/alice"
)

// Handler wires HTTP routes for the support module.
type Handler struct {
	svc        supportdomain.Service
	jsonLogger *logger.Logger
}

// NewHTTPHandler returns a new Handler for the support module.
func NewHTTPHandler(svc supportdomain.Service, jsonLogger *logger.Logger) *Handler {
	return &Handler{svc: svc, jsonLogger: jsonLogger}
}

// RegisterRoutes registers the user and staff support routes on the given mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux, userChain, adminChain alice.Chain) {
	mux.Handle("GET /api/v1/support/chat", userChain.ThenFunc(h.getOpenChat))
	mux.Handle("GET /api/v1/support/chat/unread", userChain.ThenFunc(h.getUnread))
	mux.Handle("GET /api/v1/support/chats", userChain.ThenFunc(h.getUserChats))
	mux.Handle("GET /api/v1/support/chats/{id}/messages", userChain.ThenFunc(h.getUserMessages))
	mux.Handle("POST /api/v1/support/chats/{id}/reopen", userChain.ThenFunc(h.reopenOwnChat))

	mux.Handle("GET /api/v1/admin/support/chats", adminChain.ThenFunc(h.getChats))
	mux.Handle("GET /api/v1/admin/support/chats/{id}", adminChain.ThenFunc(h.getChat))
	mux.Handle("GET /api/v1/admin/support/chats/{id}/messages", adminChain.ThenFunc(h.getStaffMessages))
	mux.Handle("PUT /api/v1/admin/support/chats/{id}/status", adminChain.ThenFunc(h.setStatus))
}
