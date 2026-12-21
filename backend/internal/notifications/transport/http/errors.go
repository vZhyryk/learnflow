package notificationshttp

import (
	"errors"
	"fmt"
	"net/http"

	"learnflow_backend/internal/infrastructure/helpers"
	notificationsdomain "learnflow_backend/internal/notifications/domain"
	appcontext "learnflow_backend/internal/shared/context"
)

func (h *Handler) handleErrorResponse(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, notificationsdomain.ErrNotificationNotFound) {
		h.handleErrorRespond(r, "notification_not_found", func() error {
			return helpers.NotFoundResponse(w)
		})
		return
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

// handleErrorRespond runs fn and logs (never returns) a failure to write the response —
// by this point the handler has nothing left to do about it.
func (h *Handler) handleErrorRespond(r *http.Request, caseName string, fn func() error) {
	helpers.LogRespondError(h.jsonLogger, r, caseName, nil, fn)
}
