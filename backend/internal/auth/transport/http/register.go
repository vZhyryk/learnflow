package authhttp

import (
	authdomain "learnflow_backend/internal/auth/domain"
	"learnflow_backend/internal/infrastructure/helpers"
	"net/http"
)

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	var req authdomain.RegisterRequest
	if !helpers.DecodeAndValidate(w, r, h.jsonLogger, &req, nil) {
		return
	}

	ctx := r.Context()
	userID, err := h.svc.Register(ctx, req)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	// The same answer as for a taken email, so registration cannot be used to probe addresses.
	err = helpers.WriteJSON(w, http.StatusAccepted, helpers.Envelope{"message": registerAcceptedMessage}, nil)
	if err != nil {
		h.jsonLogger.Error(err, map[string]any{"event": registerEvent, "path": r.URL.Path})
	}

	h.logAuthEvent(r, registerEvent, map[string]any{"user_id": userID})
}
