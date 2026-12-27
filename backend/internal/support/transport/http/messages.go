package supporthttp

import (
	"net/http"

	"learnflow_backend/internal/infrastructure/helpers"
	appcontext "learnflow_backend/internal/shared/context"
	"learnflow_backend/internal/shared/pagination"
	supportdomain "learnflow_backend/internal/support/domain"
)

func (h *Handler) getUserMessages(w http.ResponseWriter, r *http.Request) {
	h.getMessages(w, r, false)
}

func (h *Handler) getStaffMessages(w http.ResponseWriter, r *http.Request) {
	h.getMessages(w, r, true)
}

// getMessages returns what followed ?after=, or without it a page of the history, newest first.
func (h *Handler) getMessages(w http.ResponseWriter, r *http.Request, staff bool) {
	user := appcontext.MustUserFromContext(r.Context())
	id, ok := h.chatID(w, r)
	if !ok {
		return
	}
	actor := supportdomain.Actor{ID: user.ID, Staff: staff}

	if r.URL.Query().Has("after") {
		messages, hasMore, err := h.svc.GetMessagesAfter(r.Context(), id, r.URL.Query().Get("after"), actor)
		if err != nil {
			h.handleErrorResponse(w, r, err)
			return
		}
		h.write(w, r, helpers.Envelope{"messages": messages, "has_more": hasMore})
		return
	}

	messages, total, err := h.svc.GetMessages(r.Context(), id, actor, pagination.ParsePaginationParams(r))
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}
	h.write(w, r, helpers.Envelope{"messages": messages, "total": total})
}

// getChat returns one chat, so that a link to it works without paging through the list.
func (h *Handler) getChat(w http.ResponseWriter, r *http.Request) {
	id, ok := h.chatID(w, r)
	if !ok {
		return
	}
	chat, err := h.svc.GetChat(r.Context(), id)
	if err != nil {
		h.handleErrorResponse(w, r, err)
		return
	}
	h.write(w, r, helpers.Envelope{"chat": chat})
}
