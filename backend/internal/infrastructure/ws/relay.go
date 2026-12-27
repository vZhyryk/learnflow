package ws

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/infrastructure/metrics"
	"learnflow_backend/internal/shared/rediskeys"
)

// Bus is the publish/subscribe channel shared by the API replicas; *redis.Instance implements it.
type Bus interface {
	Publish(ctx context.Context, channel string, payload []byte) error
	Subscribe(ctx context.Context, channel string, subscribed func(), receive func(payload []byte))
}

// heartbeatType is an envelope that only proves the subscription delivers; it never reaches a socket.
const heartbeatType = "relay.heartbeat"

// heartbeatInterval is how often each replica publishes a heartbeat; a variable for tests.
var heartbeatInterval = 15 * time.Second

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
	hub     *Hub
	bus     Bus
	lg      *logger.Logger
	ready   chan struct{}
	once    sync.Once
	metrics *metrics.SocketMetrics
}

// NewRelay returns a relay between bus and hub; Run has to be started for anything to be delivered.
func NewRelay(hub *Hub, bus Bus, lg *logger.Logger, socketMetrics *metrics.SocketMetrics) *Relay {
	return &Relay{hub: hub, bus: bus, lg: lg, ready: make(chan struct{}), metrics: socketMetrics}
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
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()

	wg.Add(1)
	go func() {
		defer wg.Done()
		r.heartbeat(ctx, heartbeatInterval)
	}()

	r.bus.Subscribe(ctx, rediskeys.SocketEvents, r.subscribed, r.deliver)
}

// heartbeat keeps something on the bus, so that a silent subscription can be told from a quiet chat.
func (r *Relay) heartbeat(ctx context.Context, interval time.Duration) {
	defer r.recoverPanic("ws.heartbeat")

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		if err := r.Publish(ctx, "", ServerMessage{Type: heartbeatType}, ""); err != nil && ctx.Err() == nil {
			r.lg.Error(fmt.Errorf("ws.heartbeat: %w", err), nil)
		}
	}
}

// Ready is closed once the first subscription is confirmed. Only tests wait for it.
func (r *Relay) Ready() <-chan struct{} { return r.ready }

// subscribed runs at start and again after every lost Redis connection (go-redis resubscribes by itself). Events
// published in between are lost, so all clients are disconnected to reload them; at start there are none.
func (r *Relay) subscribed() {
	defer r.recoverPanic("ws.subscribed")

	r.hub.DisconnectAll()
	r.once.Do(func() { close(r.ready) })
}

func (r *Relay) deliver(payload []byte) {
	defer r.recoverPanic("ws.deliver")

	var e envelope
	if err := json.Unmarshal(payload, &e); err != nil {
		r.lg.Error(fmt.Errorf("ws.deliver: %w", err), nil)
		return
	}
	r.metrics.RelayReceived()
	if e.Type == heartbeatType {
		return
	}
	r.hub.Broadcast(e.UserID, ServerMessage{Type: e.Type, Data: e.Data}, e.Except)
}

// recoverPanic keeps the process and the subscription alive; a panic in a bare goroutine would stop the server.
func (r *Relay) recoverPanic(op string) {
	if rec := recover(); rec != nil {
		r.lg.Error(fmt.Errorf("%s: panic: %v", op, rec), nil)
	}
}
