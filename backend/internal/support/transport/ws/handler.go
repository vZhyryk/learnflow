// Package supportws is the support chat WebSocket transport; authentication happens in the middleware.
package supportws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"learnflow_backend/internal/infrastructure/helpers"
	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/infrastructure/ws"
	appcontext "learnflow_backend/internal/shared/context"
	"learnflow_backend/internal/shared/validator"
	supportdomain "learnflow_backend/internal/support/domain"

	"github.com/coder/websocket"
	"github.com/justinas/alice"
)

// Message types of the support chat protocol.
const (
	typeMessage = "message"
	typeRead    = "read"
	typeError   = "error"
)

// commandTimeout bounds the database work and the reply of one command.
const commandTimeout = 10 * time.Second

var (
	errTooMany     = errors.New("too many messages")
	errUnknownType = errors.New("unknown message type")
	errBadData     = errors.New("invalid data")
)

// clientErrors are safe to show to the client as they are.
var clientErrors = []error{
	errTooMany, errUnknownType, errBadData,
	supportdomain.ErrChatNotFound, supportdomain.ErrChatClosed, supportdomain.ErrEmptyMessage,
	supportdomain.ErrMessageTooLong, supportdomain.ErrInvalidReply, supportdomain.ErrInvalidMessageID,
}

// commandData is the data of "message" and "read"; chat_id is ignored for a user's message.
type commandData struct {
	supportdomain.NewMessage
	ChatID string `json:"chat_id"`
	UpTo   string `json:"up_to"`
}

// Handler serves the user and staff support sockets.
type Handler struct {
	svc        supportdomain.SocketService
	hub        *ws.Hub
	jsonLogger *logger.Logger
	limits     *limits
}

// NewHandler returns a socket handler over svc.
func NewHandler(svc supportdomain.SocketService, hub *ws.Hub, jsonLogger *logger.Logger) *Handler {
	return &Handler{svc: svc, hub: hub, jsonLogger: jsonLogger, limits: newLimits()}
}

// RegisterRoutes mounts the sockets; each chain must put an authenticated ws.Session into the context.
func (h *Handler) RegisterRoutes(mux *http.ServeMux, userChain, staffChain alice.Chain) {
	mux.Handle("GET /api/v1/support/ws", userChain.Then(h.serve(false)))
	mux.Handle("GET /api/v1/admin/support/ws", staffChain.Then(h.serve(true)))
}

func (h *Handler) serve(staff bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session := ws.SessionFromContext(r.Context())
		if session == nil {
			h.logError(r, errors.New("supportws.serve: no session in context"))
			helpers.LogRespondError(h.jsonLogger, r, "support_socket_no_session", nil, func() error {
				return helpers.ServerErrorResponse(w)
			})
			return
		}

		userID := session.User.ID
		if !h.limits.connect(userID) {
			ws.Close(session.Conn, h.jsonLogger, r, websocket.StatusTryAgainLater, "too many connections")
			return
		}
		defer h.limits.disconnect(userID)

		client := ws.NewClient(r.Context(), session)
		unregister := h.hub.Register(client, userID, staff)
		defer unregister()

		h.readLoop(r.WithContext(ws.WithClient(r.Context(), client)), session, client, supportdomain.Actor{ID: userID, Staff: staff})
	}
}

func (h *Handler) readLoop(r *http.Request, session *ws.Session, client *ws.Client, actor supportdomain.Actor) {
	for {
		msg, err := session.Read(r.Context())
		if err != nil {
			if !errors.Is(err, ws.ErrClient) {
				h.logError(r, fmt.Errorf("supportws.readLoop: %w", err))
			}
			return
		}
		h.answer(r, client, actor, msg)
	}
}

// answer runs one command and replies to its sender; the others get the event from the broadcaster.
func (h *Handler) answer(r *http.Request, client *ws.Client, actor supportdomain.Actor, msg ws.ClientMessage) {
	ctx, cancel := context.WithTimeout(r.Context(), commandTimeout)
	defer cancel()

	reply := ws.ServerMessage{Type: msg.Type, RequestID: msg.RequestID}
	data, err := h.run(ctx, actor, msg)
	if err != nil {
		reply.Type, reply.Error = typeError, h.errorText(r, err)
	} else {
		reply.Data = data
	}

	client.Send(reply)
}

func (h *Handler) run(ctx context.Context, actor supportdomain.Actor, msg ws.ClientMessage) (any, error) {
	if !h.limits.allow(actor.ID, msg.Type == typeMessage) {
		return nil, errTooMany
	}
	if msg.Type != typeMessage && msg.Type != typeRead {
		return nil, errUnknownType
	}

	var data commandData
	if err := json.Unmarshal(msg.Data, &data); err != nil {
		return nil, errBadData
	}
	// A user's own message goes to their open chat; every other command names the chat.
	if (actor.Staff || msg.Type == typeRead) && !validator.IsValidUUID(data.ChatID) {
		return nil, supportdomain.ErrChatNotFound
	}

	if msg.Type == typeRead {
		return h.markRead(ctx, actor, data)
	}
	return h.send(ctx, actor, data)
}

func (h *Handler) markRead(ctx context.Context, actor supportdomain.Actor, data commandData) (any, error) {
	count, err := h.svc.MarkRead(ctx, data.ChatID, data.UpTo, actor)
	if err != nil {
		return nil, err
	}
	return supportdomain.ReadReceipt{ChatID: data.ChatID, UpTo: data.UpTo, Count: count}, nil
}

func (h *Handler) send(ctx context.Context, actor supportdomain.Actor, data commandData) (any, error) {
	if actor.Staff {
		return h.svc.SendStaffMessage(ctx, data.ChatID, actor.ID, data.NewMessage)
	}
	return h.svc.SendUserMessage(ctx, actor.ID, data.NewMessage)
}

// errorText returns the text for the client; anything unexpected is logged and hidden.
func (h *Handler) errorText(r *http.Request, err error) string {
	for _, known := range clientErrors {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	h.logError(r, fmt.Errorf("supportws.answer: %w", err))
	return "internal error"
}

func (h *Handler) logError(r *http.Request, err error) {
	h.jsonLogger.Error(err, map[string]any{
		"path":       r.URL.Path,
		"ip":         appcontext.IPAddressFromContext(r.Context()),
		"request_id": appcontext.RequestIDFromContext(r.Context()),
	})
}
