package notificationshttp

import (
	"errors"
	"net/http"

	"learnflow_backend/internal/infrastructure/helpers"
	appcontext "learnflow_backend/internal/shared/context"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/validator"
)

var errUnreadNotBool = errors.New("unread must be true or false")

func (h *Handler) getInbox(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)

	unreadOnly, ok := h.parseUnread(w, r)
	if !ok {
		return
	}

	inbox, err := h.svc.GetInbox(ctx, user.ID, pagination.ParsePaginationParams(r), unreadOnly)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.write(w, r, user.ID, helpers.Envelope{"notifications": inbox.Notifications, "total": inbox.Total, "unread_count": inbox.UnreadCount})
}

// parseUnread reads ?unread=true|false; a missing value means false, any other value is a 400.
func (h *Handler) parseUnread(w http.ResponseWriter, r *http.Request) (value, ok bool) {
	raw := r.URL.Query().Get("unread")
	if raw == "" {
		return false, true
	}

	if raw != "true" && raw != "false" {
		h.handleErrorRespond(r, "unread_not_bool", func() error {
			return helpers.BadRequestResponse(w, errUnreadNotBool)
		})
		return false, false
	}

	return raw == "true", true
}

func (h *Handler) markRead(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)

	id := r.PathValue("id")
	if !validator.IsValidUUID(id) {
		h.handleErrorRespond(r, "notification_id_not_uuid", func() error {
			return helpers.NotFoundResponse(w)
		})
		return
	}

	if err := h.svc.MarkRead(ctx, id, user.ID); err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.write(w, r, user.ID, helpers.Envelope{"message": "notification was marked as read"})
}

func (h *Handler) markAllRead(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := appcontext.MustUserFromContext(ctx)

	marked, err := h.svc.MarkAllRead(ctx, user.ID)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}

	h.write(w, r, user.ID, helpers.Envelope{"marked": marked})
}

func (h *Handler) write(w http.ResponseWriter, r *http.Request, userID string, body helpers.Envelope) {
	if err := helpers.WriteJSON(w, http.StatusOK, body, nil); err != nil {
		h.jsonLogger.Error(err, map[string]any{"user_id": userID, "path": r.URL.Path})
	}
}
