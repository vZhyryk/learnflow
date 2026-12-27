package supportws

import (
	"context"
	"fmt"
	"time"

	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/infrastructure/metrics"
	appcontext "learnflow_backend/internal/shared/context"

	"learnflow_backend/internal/infrastructure/ws"
	supportdomain "learnflow_backend/internal/support/domain"
)

// publishTimeout bounds publishing, which happens after the request's own work is committed.
const publishTimeout = 3 * time.Second

// Relay sends a message to the connections of every replica; *ws.Relay implements it.
type Relay interface {
	Publish(ctx context.Context, userID string, msg ws.ServerMessage, except string) error
}

// Broadcaster delivers chat events to the chat owner and to the staff, whichever replica they are connected to.
type Broadcaster struct {
	relay      Relay
	jsonLogger *logger.Logger
	metrics    *metrics.SocketMetrics
}

var _ supportdomain.Broadcaster = (*Broadcaster)(nil)

// NewBroadcaster returns a broadcaster over relay.
func NewBroadcaster(relay Relay, jsonLogger *logger.Logger, socketMetrics *metrics.SocketMetrics) *Broadcaster {
	return &Broadcaster{relay: relay, jsonLogger: jsonLogger, metrics: socketMetrics}
}

// Broadcast publishes the event; the connection that caused it is skipped, as it gets the reply instead.
// A failure is only logged: the change is saved and clients catch up over REST.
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

	// The change is committed, so a client that has just left must not stop the others from learning about it.
	publishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
	defer cancel()

	if err := b.relay.Publish(publishCtx, event.ChatUserID, msg, ws.ClientFromContext(ctx).ID()); err != nil {
		b.metrics.PublishFailed()
		b.jsonLogger.Error(fmt.Errorf("supportws.Broadcast: %w", err), map[string]any{
			"event":      string(event.Type),
			"request_id": appcontext.RequestIDFromContext(ctx),
		})
	}
}
