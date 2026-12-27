package supporthttp

import (
	"errors"
	"fmt"
	"net/http"

	"learnflow_backend/internal/infrastructure/helpers"
	appcontext "learnflow_backend/internal/shared/context"
	supportdomain "learnflow_backend/internal/support/domain"
)

var conflictErrors = []error{
	supportdomain.ErrChatClosed,
	supportdomain.ErrChatAlreadyOpen,
	supportdomain.ErrOpenChatExists,
	supportdomain.ErrReopenExpired,
}

func (h *Handler) handleErrorResponse(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, supportdomain.ErrChatNotFound):
		h.notFound(w, r, "support_chat_not_found")
		return
	case errors.Is(err, supportdomain.ErrInvalidMessageID):
		h.badRequest(w, r, "support_invalid_message_id", supportdomain.ErrInvalidMessageID)
		return
	}

	for _, conflict := range conflictErrors {
		if errors.Is(err, conflict) {
			h.handleErrorRespond(r, "support_conflict", func() error {
				return helpers.ErrorResponse(w, http.StatusConflict, conflict.Error())
			})
			return
		}
	}

	h.jsonLogger.Error(err, map[string]any{
		"path":       r.URL.Path,
		"ip":         appcontext.IPAddressFromContext(r.Context()),
		"error_type": fmt.Sprintf("%T", err),
	})
	h.handleErrorRespond(r, "server_error_response_write", func() error {
		return helpers.ServerErrorResponse(w)
	})
}

func (h *Handler) notFound(w http.ResponseWriter, r *http.Request, caseName string) {
	h.handleErrorRespond(r, caseName, func() error { return helpers.NotFoundResponse(w) })
}

func (h *Handler) badRequest(w http.ResponseWriter, r *http.Request, caseName string, err error) {
	h.handleErrorRespond(r, caseName, func() error { return helpers.BadRequestResponse(w, err) })
}

// handleErrorRespond runs fn and logs (never returns) a failure to write the response.
func (h *Handler) handleErrorRespond(r *http.Request, caseName string, fn func() error) {
	helpers.LogRespondError(h.jsonLogger, r, caseName, nil, fn)
}

func (h *Handler) write(w http.ResponseWriter, r *http.Request, body helpers.Envelope) {
	h.handleErrorRespond(r, "support_response_write", func() error {
		return helpers.WriteJSON(w, http.StatusOK, body, nil)
	})
}
