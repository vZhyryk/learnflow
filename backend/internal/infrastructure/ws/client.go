package ws

import (
	"context"
	"crypto/rand"
	"sync"
	"time"

	"github.com/coder/websocket/wsjson"
)

const (
	// queueSize is how many messages may wait for one connection before it counts as too slow.
	queueSize    = 16
	writeTimeout = 10 * time.Second
)

type clientKey struct{}

// Client is the writing side of a session: a bounded queue drained by its own goroutine.
type Client struct {
	id      string
	session *Session
	queue   chan ServerMessage
	once    sync.Once
}

// NewClient starts the writer, which stops when ctx is done.
func NewClient(ctx context.Context, session *Session) *Client {
	c := &Client{id: rand.Text(), session: session, queue: make(chan ServerMessage, queueSize)}
	go c.write(ctx)

	return c
}

// ID identifies the connection across replicas; empty for a nil client.
func (c *Client) ID() string {
	if c == nil {
		return ""
	}
	return c.id
}

// WithClient marks ctx with the client that caused the work, so a broadcast can skip it.
func WithClient(ctx context.Context, c *Client) context.Context {
	return context.WithValue(ctx, clientKey{}, c)
}

// ClientFromContext returns the client put by WithClient, or nil.
func ClientFromContext(ctx context.Context) *Client {
	c, ok := ctx.Value(clientKey{}).(*Client)
	if !ok {
		return nil
	}
	return c
}

// Send queues msg without blocking; a client whose queue is full is disconnected and catches up after reconnecting.
func (c *Client) Send(msg ServerMessage) {
	select {
	case c.queue <- msg:
	default:
		c.once.Do(func() { go c.drop() })
	}
}

// drop cuts the connection without a close frame: the writer may be stuck in a write.
func (c *Client) drop() {
	defer c.session.recoverPanic("ws.drop")

	c.session.setReason(ReasonSlow)
	CloseNow(c.session.Conn, c.session.lg, c.session.r)
}

func (c *Client) write(ctx context.Context) {
	defer c.session.recoverPanic("ws.write")

	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-c.queue:
			if !c.writeOne(ctx, msg) {
				return
			}
		}
	}
}

func (c *Client) writeOne(ctx context.Context, msg ServerMessage) bool {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()

	// The library closes the connection on a failed write; the reader then ends the session.
	return wsjson.Write(ctx, c.session.Conn, msg) == nil
}
