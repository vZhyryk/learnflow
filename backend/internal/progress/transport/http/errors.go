package progresshttp

import (
	"errors"
	"fmt"
	"net/http"

	"learnflow_backend/internal/infrastructure/helpers"
	progressdomain "learnflow_backend/internal/progress/domain"
	appcontext "learnflow_backend/internal/shared/context"
)

func (h *Handler) handleErrorResponse(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, progressdomain.ErrContentNotFound),
		errors.Is(err, progressdomain.ErrCourseNotFound),
		errors.Is(err, progressdomain.ErrUserNotFound):
		h.handleErrorRespond(r, "not_found", func() error {
			return helpers.NotFoundResponse(w)
		})

	case errors.Is(err, progressdomain.ErrNoAccess):
		h.handleErrorRespond(r, "no_access", func() error {
			return helpers.ErrorResponse(w, http.StatusForbidden, helpers.RootError(err).Error())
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

// handleBadRequest answers 400 for malformed client input read at the edge (path values).
func (h *Handler) handleBadRequest(w http.ResponseWriter, r *http.Request, err error) {
	h.handleErrorRespond(r, "bad_request", func() error {
		return helpers.BadRequestResponse(w, err)
	})
}

// handleErrorRespond runs fn and logs (never returns) a failure to write the response.
func (h *Handler) handleErrorRespond(r *http.Request, caseName string, fn func() error) {
	helpers.LogRespondError(h.jsonLogger, r, caseName, nil, fn)
}
