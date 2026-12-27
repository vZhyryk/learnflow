package supportws

import (
	"context"

	"learnflow_backend/internal/infrastructure/ws"
	supportdomain "learnflow_backend/internal/support/domain"
)

// Broadcaster delivers chat events to the connections of this process.
type Broadcaster struct {
	hub *ws.Hub
}

var _ supportdomain.Broadcaster = (*Broadcaster)(nil)

// NewBroadcaster returns a broadcaster over hub.
func NewBroadcaster(hub *ws.Hub) *Broadcaster {
	return &Broadcaster{hub: hub}
}

// Broadcast sends the event to the chat's owner and the staff; the connection in ctx already has its reply.
func (b *Broadcaster) Broadcast(ctx context.Context, event supportdomain.Event) {
	msg := ws.ServerMessage{Type: string(event.Type)}
	switch event.Type {
	case supportdomain.EventMessage:
		msg.Data = event.Message
	case supportdomain.EventRead:
		msg.Data = event.Read
	case supportdomain.EventStatus:
		msg.Data = event.Status
	}

	b.hub.Broadcast(event.ChatUserID, msg, ws.ClientFromContext(ctx))
}
