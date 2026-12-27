package ws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"learnflow_backend/internal/shared/testutil"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	. "github.com/smartystreets/goconvey/convey"
)

// queued returns a client without a writer, so the test can look at what was queued.
func queued() *Client { return &Client{queue: make(chan ServerMessage, queueSize)} }

func TestHubBroadcast(t *testing.T) {
	Convey("Given a user with two connections, another user and a staff member", t, func() {
		hub := NewHub()
		first, second, other, staff := queued(), queued(), queued(), queued()
		first.id, second.id, other.id, staff.id = "a", "b", "c", "d"
		leave := hub.Register(first, "user-1", false)
		hub.Register(second, "user-1", false)
		hub.Register(other, "user-2", false)
		leaveStaff := hub.Register(staff, "admin-1", true)

		Convey("The owner and the staff get the message, except the sender", func() {
			hub.Broadcast("user-1", ServerMessage{Type: "message"}, first.ID())

			So(len(first.queue), ShouldEqual, 0)
			So(len(second.queue), ShouldEqual, 1)
			So(len(staff.queue), ShouldEqual, 1)
			So(len(other.queue), ShouldEqual, 0)
		})

		Convey("Removed connections get nothing and empty users are forgotten", func() {
			leave()
			leaveStaff()
			hub.Broadcast("user-1", ServerMessage{Type: "message"}, "")
			So(len(first.queue), ShouldEqual, 0)
			So(len(staff.queue), ShouldEqual, 0)
			So(len(second.queue), ShouldEqual, 1)

			hub.remove(second, "user-1")
			So(hub.users, ShouldNotContainKey, "user-1")
		})
	})
}

// withSocket runs serve on a real connection and returns the client side.
func withSocket(ctx context.Context, t *testing.T, serve func(*Session)) *websocket.Conn {
	t.Helper()

	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		lg := testutil.NewTestLogger()
		defer CloseNow(conn, lg, r)

		serve(&Session{Conn: conn, lg: lg, r: r})
		<-done
	}))
	client := testutil.DialSocket(ctx, t, server.URL)
	t.Cleanup(func() {
		close(done)
		server.Close()
	})

	return client
}

func TestClient(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	Convey("Given a client over a real connection", t, func() {
		Convey("Queued messages are written in order", func() {
			client := withSocket(ctx, t, func(s *Session) {
				c := NewClient(ctx, s)
				c.Send(ServerMessage{Type: "one"})
				c.Send(ServerMessage{Type: "two"})
			})

			for _, want := range []string{"one", "two"} {
				var got ServerMessage
				So(wsjson.Read(ctx, client, &got), ShouldBeNil)
				So(got.Type, ShouldEqual, want)
			}
		})

		Convey("A client whose queue is full is disconnected without blocking the sender", func() {
			sessions := make(chan *Session, 1)
			client := withSocket(ctx, t, func(s *Session) {
				sessions <- s
				slow := &Client{session: s, queue: make(chan ServerMessage, 1)}
				for range 5 {
					slow.Send(ServerMessage{Type: "message"})
				}
			})

			_, _, err := client.Read(ctx)
			So(err, ShouldNotBeNil)
			So(ctx.Err(), ShouldBeNil)
			So((<-sessions).CloseReason(), ShouldEqual, ReasonSlow)
		})

		Convey("The context carries the client", func() {
			c := queued()
			So(ClientFromContext(WithClient(ctx, c)), ShouldEqual, c)
			So(ClientFromContext(ctx), ShouldBeNil)
		})
	})
}

// hubMember registers a connection that is being read, as a handler's loop would, and greets it.
func hubMember(ctx context.Context, t *testing.T, hub *Hub, userID string, staff bool) *websocket.Conn {
	t.Helper()

	return withSocket(ctx, t, func(s *Session) {
		hub.Register(NewClient(ctx, s), userID, staff)
		go func() {
			// The pending Read completes the close handshake.
			_, _, err := s.Conn.Read(ctx)
			t.Log(err)
		}()
		NewClient(ctx, s).Send(ServerMessage{Type: "ready"})
	})
}

// lastStatus reads until the connection ends and returns how it was closed.
func lastStatus(ctx context.Context, client *websocket.Conn) websocket.StatusCode {
	for {
		if _, _, err := client.Read(ctx); err != nil {
			return websocket.CloseStatus(err)
		}
	}
}

func TestHubShutdown(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	Convey("Given connected user and staff clients", t, func() {
		hub := NewHub()
		user, staff := hubMember(ctx, t, hub, "user-1", false), hubMember(ctx, t, hub, "admin-1", true)
		for _, client := range []*websocket.Conn{user, staff} {
			var msg ServerMessage
			So(wsjson.Read(ctx, client, &msg), ShouldBeNil)
		}

		Convey("Shutdown tells each of them to go away, and latecomers too", func() {
			done := make(chan struct{})
			go func() {
				hub.Shutdown()
				close(done)
			}()
			So(lastStatus(ctx, user), ShouldEqual, websocket.StatusGoingAway)
			So(lastStatus(ctx, staff), ShouldEqual, websocket.StatusGoingAway)
			<-done

			So(lastStatus(ctx, hubMember(ctx, t, hub, "user-2", false)), ShouldEqual, websocket.StatusGoingAway)
		})
	})
}
