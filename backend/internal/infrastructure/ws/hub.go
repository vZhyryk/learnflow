package ws

import (
	"sync"

	"github.com/coder/websocket"
)

// Hub knows the open connections of this process and fans messages out to them.
type Hub struct {
	mu    sync.RWMutex
	users map[string]map[*Client]struct{}
	staff map[*Client]struct{}
	down  bool
}

// NewHub returns an empty hub.
func NewHub() *Hub {
	return &Hub{users: map[string]map[*Client]struct{}{}, staff: map[*Client]struct{}{}}
}

// Register adds a staff connection or one of userID's own; the returned func removes it.
func (h *Hub) Register(c *Client, userID string, staff bool) (unregister func()) {
	h.mu.Lock()
	defer h.mu.Unlock()

	// An upgrade that finished after Shutdown must not outlive it.
	if h.down {
		go c.closeWith(websocket.StatusGoingAway, "server shutting down")
	}
	if staff {
		h.staff[c] = struct{}{}
	} else {
		if h.users[userID] == nil {
			h.users[userID] = map[*Client]struct{}{}
		}
		h.users[userID][c] = struct{}{}
	}

	return func() { h.remove(c, userID) }
}

// Shutdown closes every connection, and any registered later, with "going away" so clients reconnect elsewhere.
// http.Server.Shutdown does not track hijacked connections, so this has to be called next to it.
func (h *Hub) Shutdown() {
	closeAll(h.shutDown(), websocket.StatusGoingAway, "server shutting down")
}

// DisconnectAll closes every connection with "try again later"; new ones are still accepted.
func (h *Hub) DisconnectAll() {
	h.mu.RLock()
	all := h.all()
	h.mu.RUnlock()

	closeAll(all, websocket.StatusTryAgainLater, "events were missed")
}

func closeAll(clients []*Client, code websocket.StatusCode, reason string) {
	var wg sync.WaitGroup
	for _, c := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.closeWith(code, reason)
		}()
	}
	wg.Wait()
}

func (h *Hub) shutDown() []*Client {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.down = true

	return h.all()
}

// all lists the connections; the caller holds mu.
func (h *Hub) all() []*Client {
	all := make([]*Client, 0, len(h.staff)+len(h.users))
	for c := range h.staff {
		all = append(all, c)
	}
	for _, group := range h.users {
		for c := range group {
			all = append(all, c)
		}
	}

	return all
}

// closeWith performs the close handshake, which the handler's pending Read completes.
func (c *Client) closeWith(code websocket.StatusCode, reason string) {
	defer c.session.recoverPanic("ws.closeWith")

	c.session.close(code, reason)
}

// Broadcast sends msg to userID's connections and to every staff connection, except the one with id except.
func (h *Hub) Broadcast(userID string, msg ServerMessage, except string) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for _, group := range []map[*Client]struct{}{h.users[userID], h.staff} {
		for c := range group {
			if except == "" || c.id != except {
				c.Send(msg)
			}
		}
	}
}

func (h *Hub) remove(c *Client, userID string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	delete(h.staff, c)
	delete(h.users[userID], c)
	if len(h.users[userID]) == 0 {
		delete(h.users, userID)
	}
}
