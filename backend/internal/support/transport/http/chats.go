package supporthttp

import (
	"errors"
	"net/http"

	"learnflow_backend/internal/infrastructure/helpers"
	appcontext "learnflow_backend/internal/shared/context"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/validator"
	supportdomain "learnflow_backend/internal/support/domain"
)

var errInvalidStatus = errors.New("status must be open or closed")

type statusRequest struct {
	Status supportdomain.ChatStatus `json:"status"`
}

func validStatus(status supportdomain.ChatStatus) bool {
	return status == supportdomain.ChatOpen || status == supportdomain.ChatClosed
}

// chatID reads the {id} path value; a malformed id is a chat that does not exist.
func (h *Handler) chatID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !validator.IsValidUUID(id) {
		h.notFound(w, r, "support_chat_id_not_uuid")
		return "", false
	}
	return id, true
}

func (h *Handler) getOpenChat(w http.ResponseWriter, r *http.Request) {
	user := appcontext.MustUserFromContext(r.Context())

	chat, err := h.svc.GetOpenChat(r.Context(), user.ID)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}
	h.write(w, r, helpers.Envelope{"chat": chat})
}

func (h *Handler) getUnread(w http.ResponseWriter, r *http.Request) {
	user := appcontext.MustUserFromContext(r.Context())

	unread, err := h.svc.CountUnread(r.Context(), user.ID)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}
	h.write(w, r, helpers.Envelope{"unread_count": unread})
}

func (h *Handler) getUserChats(w http.ResponseWriter, r *http.Request) {
	user := appcontext.MustUserFromContext(r.Context())

	chats, total, err := h.svc.GetUserChats(r.Context(), user.ID, pagination.ParsePaginationParams(r))
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}
	h.write(w, r, helpers.Envelope{"chats": chats, "total": total})
}

func (h *Handler) getChats(w http.ResponseWriter, r *http.Request) {
	status := supportdomain.ChatStatus(r.URL.Query().Get("status"))
	if status != "" && !validStatus(status) {
		h.badRequest(w, r, "support_invalid_status", errInvalidStatus)
		return
	}

	chats, total, err := h.svc.GetChats(r.Context(), status, pagination.ParsePaginationParams(r))
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}
	h.write(w, r, helpers.Envelope{"chats": chats, "total": total})
}

func (h *Handler) reopenOwnChat(w http.ResponseWriter, r *http.Request) {
	user := appcontext.MustUserFromContext(r.Context())
	id, ok := h.chatID(w, r)
	if !ok {
		return
	}

	if err := h.svc.Reopen(r.Context(), id, supportdomain.Actor{ID: user.ID}); err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}
	h.write(w, r, helpers.Envelope{"status": supportdomain.ChatOpen})
}

func (h *Handler) setStatus(w http.ResponseWriter, r *http.Request) {
	user := appcontext.MustUserFromContext(r.Context())
	id, ok := h.chatID(w, r)
	if !ok {
		return
	}

	var req statusRequest
	if err := helpers.ReadJSON(w, r, &req); err != nil {
		h.badRequest(w, r, "support_status_body", err)
		return
	}
	if !validStatus(req.Status) {
		h.badRequest(w, r, "support_invalid_status", errInvalidStatus)
		return
	}

	var err error
	if req.Status == supportdomain.ChatClosed {
		err = h.svc.Close(r.Context(), id, user.ID)
	} else {
		err = h.svc.Reopen(r.Context(), id, supportdomain.Actor{ID: user.ID, Staff: true})
	}
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}
	h.write(w, r, helpers.Envelope{"status": req.Status})
}
