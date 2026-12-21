package activityhttp

import (
	"fmt"
	"net/http"

	"learnflow_backend/internal/infrastructure/helpers"
	appcontext "learnflow_backend/internal/shared/context"
)

// handleErrorResponse answers every service failure with a 500: reading the history has no client-caused error.
func (h *Handler) handleErrorResponse(w http.ResponseWriter, r *http.Request, err error) {
	h.jsonLogger.Error(err, map[string]any{
		"path":       r.URL.Path,
		"ip":         appcontext.IPAddressFromContext(r.Context()),
		"error_type": fmt.Sprintf("%T", err),
	})
	helpers.LogRespondError(h.jsonLogger, r, "server_error_response_write", nil, func() error {
		return helpers.ServerErrorResponse(w)
	})
}
