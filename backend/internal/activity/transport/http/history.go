package activityhttp

import (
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
		h.handleErrorResponse(w, r, err)
		return
	}

	if err = helpers.WriteJSON(w, http.StatusOK, helpers.Envelope{"history": entries, "total": total}, nil); err != nil {
		h.jsonLogger.Error(err, map[string]any{"user_id": user.ID, "path": r.URL.Path})
	}
}
