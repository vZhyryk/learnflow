package progresshttp

import (
	"net/http"
	"strings"

	"learnflow_backend/internal/infrastructure/helpers"
	progressdomain "learnflow_backend/internal/progress/domain"
	appcontext "learnflow_backend/internal/shared/context"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/validator"
)

// uuidFromPath reads the {id} path value; it answers 400 with badID and returns false when it is not a UUID.
func (h *Handler) uuidFromPath(w http.ResponseWriter, r *http.Request, badID error) (string, bool) {
	id := r.PathValue("id")
	if !validator.IsValidUUID(id) {
		h.handleBadRequest(w, r, badID)
		return "", false
	}

	return id, true
}

func (h *Handler) completeContent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)
	contentID, ok := h.uuidFromPath(w, r, progressdomain.ErrInvalidContentID)
	if !ok {
		return
	}

	result, err := h.svc.CompleteContent(ctx, user.ID, contentID)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSON(w, r, helpers.Envelope{"result": result})
}

func (h *Handler) listMyCourses(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)

	courses, total, err := h.svc.ListMyCourses(ctx, user.ID, pagination.ParsePaginationParams(r))
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSON(w, r, helpers.Envelope{"result": courses, "count": total})
}

func (h *Handler) getMyCourse(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)

	slug := strings.TrimSpace(r.PathValue("slug"))
	if slug == "" {
		h.handleBadRequest(w, r, progressdomain.ErrInvalidSlug)
		return
	}

	course, err := h.svc.GetMyCourse(ctx, user.ID, slug)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSON(w, r, helpers.Envelope{"result": course})
}

func (h *Handler) getUserProgress(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.uuidFromPath(w, r, progressdomain.ErrInvalidUserID)
	if !ok {
		return
	}

	details, total, err := h.svc.GetUserProgress(r.Context(), userID, pagination.ParsePaginationParams(r))
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSON(w, r, helpers.Envelope{"result": details, "count": total})
}

func (h *Handler) writeJSON(w http.ResponseWriter, r *http.Request, body helpers.Envelope) {
	if err := helpers.WriteJSON(w, http.StatusOK, body, nil); err != nil {
		h.jsonLogger.Error(err, map[string]any{"path": r.URL.Path})
	}
}
