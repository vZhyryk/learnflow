package usershttp

import (
	"learnflow_backend/internal/infrastructure/helpers"
	appcontext "learnflow_backend/internal/shared/context"
	usersdomain "learnflow_backend/internal/users/domain"
	"net/http"
)

func (h *Handler) getNotificationPreferences(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)

	prefs, err := h.svc.GetNotificationPreferences(ctx, user.ID)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writePreferences(w, r, user.ID, prefs)
}

func (h *Handler) changeNotificationPreferences(w http.ResponseWriter, r *http.Request) {
	var req usersdomain.ChangeNotificationPreferencesRequest
	if !helpers.DecodeAndValidate(w, r, h.jsonLogger, &req, nil) {
		return
	}

	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)
	req.UserID = &user.ID

	prefs, err := h.svc.ChangeNotificationPreferences(ctx, req)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.writePreferences(w, r, user.ID, prefs)
}

func (h *Handler) writePreferences(w http.ResponseWriter, r *http.Request, userID string, prefs *usersdomain.NotificationPreferences) {
	if err := helpers.WriteJSON(w, http.StatusOK, helpers.Envelope{"preferences": prefs}, nil); err != nil {
		h.jsonLogger.Error(err, map[string]any{"user_id": userID, "path": r.URL.Path})
	}
}
