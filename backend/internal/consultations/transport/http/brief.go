package consultationshttp

import (
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/infrastructure/helpers"
	appcontext "learnflow_backend/internal/shared/context"
	"net/http"
)

func (h *Handler) updateBrief(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)
	briefID := r.PathValue("id")

	var req consultationsdomain.UpdateBriefContextRequest
	if !helpers.DecodeAndValidate(w, r, h.jsonLogger, &req, func() {
		req.UserID = user.ID
		req.BriefID = briefID
	}) {
		return
	}

	err := h.svc.UpdateContextBrief(ctx, req)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSON(w, r, helpers.Envelope{"result": "the brief was successfully updated"})
}

func (h *Handler) addNotesToBrief(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)
	briefID := r.PathValue("id")

	var req consultationsdomain.AddBriefNotesRequest
	if !helpers.DecodeAndValidate(w, r, h.jsonLogger, &req, func() {
		req.AdminUserID = user.ID
		req.BriefID = briefID
	}) {
		return
	}

	err := h.svc.AddNotesToBrief(ctx, req)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writeJSON(w, r, helpers.Envelope{"result": "the brief notes were successfully updated"})
}
