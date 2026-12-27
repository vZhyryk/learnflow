package ws

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/shared/rediskeys"
)

// Bus is the publish/subscribe channel shared by the API replicas; *redis.Instance implements it.
type Bus interface {
	Publish(ctx context.Context, channel string, payload []byte) error
	Subscribe(ctx context.Context, channel string, subscribed func(), receive func(payload []byte))
}

// envelope is a message on its way between replicas.
type envelope struct {
	UserID string          `json:"user_id"`
	Except string          `json:"except,omitempty"`
	Type   string          `json:"type"`
	Data   json.RawMessage `json:"data,omitempty"`
}

// Relay carries messages between replicas: each one publishes to the bus and delivers to its own hub only what
// it receives from there, its own messages included.
type Relay struct {
	hub   *Hub
	bus   Bus
	lg    *logger.Logger
	ready chan struct{}
	once  sync.Once
}

// NewRelay returns a relay between bus and hub; Run has to be started for anything to be delivered.
func NewRelay(hub *Hub, bus Bus, lg *logger.Logger) *Relay {
	return &Relay{hub: hub, bus: bus, lg: lg, ready: make(chan struct{})}
}

// Publish sends msg to userID's and the staff connections of every replica, except the connection with id except.
func (r *Relay) Publish(ctx context.Context, userID string, msg ServerMessage, except string) error {
	data, err := json.Marshal(msg.Data)
	if err != nil {
		return fmt.Errorf("ws.Publish: marshal data: %w", err)
	}
	payload, err := json.Marshal(envelope{UserID: userID, Except: except, Type: msg.Type, Data: data})
	if err != nil {
		return fmt.Errorf("ws.Publish: marshal: %w", err)
	}
	if err := r.bus.Publish(ctx, rediskeys.SocketEvents, payload); err != nil {
		return fmt.Errorf("ws.Publish: %w", err)
	}
	return nil
}

// Run delivers what arrives on the bus until ctx is done.
func (r *Relay) Run(ctx context.Context) {
	r.bus.Subscribe(ctx, rediskeys.SocketEvents, r.subscribed, r.deliver)
}

// Ready is closed once the first subscription is confirmed.
func (r *Relay) Ready() <-chan struct{} { return r.ready }

// subscribed runs at start and again after every lost Redis connection (go-redis resubscribes by itself). Events
// published in between are lost, so all clients are disconnected to reload them; at start there are none.
func (r *Relay) subscribed() {
	r.hub.DisconnectAll()
	r.once.Do(func() { close(r.ready) })
}

func (r *Relay) deliver(payload []byte) {
	var e envelope
	if err := json.Unmarshal(payload, &e); err != nil {
		r.lg.Error(fmt.Errorf("ws.deliver: %w", err), nil)
		return
	}
	r.hub.Broadcast(e.UserID, ServerMessage{Type: e.Type, Data: e.Data}, e.Except)
}
