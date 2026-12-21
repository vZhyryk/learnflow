package activityhttp

import (
	"fmt"
	"net/http"

	"learnflow_backend/internal/infrastructure/helpers"
	appcontext "learnflow_backend/internal/shared/context"
	"learnflow_backend/internal/shared/pagination"
)

func (h *Handler) getUserHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)

	entries, total, err := h.svc.GetUserHistory(ctx, user.ID, pagination.ParsePaginationParams(r))
	if err != nil {
		h.jsonLogger.Error(err, map[string]any{
			"path":       r.URL.Path,
			"ip":         appcontext.IPAddressFromContext(ctx),
			"error_type": fmt.Sprintf("%T", err),
		})
		helpers.LogRespondError(h.jsonLogger, r, "server_error_response_write", nil, func() error {
			return helpers.ServerErrorResponse(w)
		})
		return
	}

	if err = helpers.WriteJSON(w, http.StatusOK, helpers.Envelope{"history": entries, "total": total}, nil); err != nil {
		h.jsonLogger.Error(err, map[string]any{"user_id": user.ID, "path": r.URL.Path})
	}
}
