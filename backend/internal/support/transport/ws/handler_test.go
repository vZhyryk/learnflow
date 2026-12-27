package supportws_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	authdomain "learnflow_backend/internal/auth/domain"
	"learnflow_backend/internal/infrastructure/ws"
	"learnflow_backend/internal/shared/testutil"
	supportdomain "learnflow_backend/internal/support/domain"
	supportws "learnflow_backend/internal/support/transport/ws"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/justinas/alice"
	. "github.com/smartystreets/goconvey/convey"
)

const (
	userID = "11111111-1111-4111-8111-111111111111"
	chatID = "22222222-2222-4222-8222-222222222222"
	msgID  = "33333333-3333-4333-8333-333333333333"
)

// mockService records the last call and returns err from every method.
type mockService struct {
	err  error
	call string
	args []string
}

func (m *mockService) SendUserMessage(_ context.Context, user string, msg supportdomain.NewMessage) (*supportdomain.Message, error) {
	m.call, m.args = "user", []string{user, msg.Body, msg.ReplyToMessageID}
	return &supportdomain.Message{ID: msgID}, m.err
}

func (m *mockService) SendStaffMessage(_ context.Context, chat, staff string, msg supportdomain.NewMessage) (*supportdomain.Message, error) {
	m.call, m.args = "staff", []string{chat, staff, msg.Body}
	return &supportdomain.Message{ID: msgID}, m.err
}

func (m *mockService) MarkRead(_ context.Context, chat, upTo string, actor supportdomain.Actor) (int64, error) {
	m.call, m.args = "read", []string{chat, upTo, actor.ID, fmt.Sprint(actor.Staff)}
	return 2, m.err
}

// session stands in for the socket middleware: it authenticates every token as userID.
func session(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		lg := testutil.NewTestLogger()
		defer ws.CloseNow(conn, lg, r)

		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		s, err := ws.Authenticate(ctx, conn, lg, r, func(context.Context, string) (authdomain.Identity, bool, error) {
			return authdomain.Identity{User: &authdomain.User{ID: userID}}, false, nil
		})
		if err != nil {
			return
		}
		next.ServeHTTP(w, r.WithContext(ws.WithSession(ctx, s)))
	})
}

func newServer(t *testing.T, svc supportdomain.SocketService) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	supportws.NewHandler(svc, ws.NewHub(), testutil.NewTestLogger()).RegisterRoutes(mux, alice.New(session), alice.New(session))
	return serveMux(t, mux)
}

func serveMux(t *testing.T, mux *http.ServeMux) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return server
}

// connect opens a socket and sends auth.
func connect(ctx context.Context, t *testing.T, server *httptest.Server, path string) *websocket.Conn {
	t.Helper()

	client, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+path, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	if resp.Body != nil {
		if err := resp.Body.Close(); err != nil {
			t.Log(err)
		}
	}
	t.Cleanup(func() { client.CloseNow() }) //nolint:errcheck,gosec // test cleanup
	if err := client.Write(ctx, websocket.MessageText, []byte(`{"type":"auth","token":"t"}`)); err != nil {
		t.Fatalf("auth: %v", err)
	}

	return client
}

func exchange(ctx context.Context, t *testing.T, client *websocket.Conn, kind, data string) ws.ServerMessage {
	t.Helper()

	command := fmt.Sprintf(`{"type":%q,"token":"t","request_id":"r1","data":%s}`, kind, data)
	if err := client.Write(ctx, websocket.MessageText, []byte(command)); err != nil {
		t.Fatalf("write: %v", err)
	}
	var reply ws.ServerMessage
	if err := wsjson.Read(ctx, client, &reply); err != nil {
		t.Fatalf("read: %v", err)
	}

	return reply
}

func TestSocketCommands(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	Convey("Given the support sockets", t, func() {
		svc := &mockService{}
		server := newServer(t, svc)
		user := connect(ctx, t, server, "/api/v1/support/ws")
		staff := connect(ctx, t, server, "/api/v1/admin/support/ws")

		Convey("A user's message goes to their own chat", func() {
			reply := exchange(ctx, t, user, "message", `{"body":"hi","chat_id":"ignored","reply_to_message_id":"`+msgID+`"}`)
			So(reply.Type, ShouldEqual, "message")
			So(reply.RequestID, ShouldEqual, "r1")
			So(reply.Data, ShouldNotBeNil)
			So(svc.args, ShouldResemble, []string{userID, "hi", msgID})
		})

		Convey("A staff reply names the chat", func() {
			reply := exchange(ctx, t, staff, "message", `{"body":"hello","chat_id":"`+chatID+`"}`)
			So(reply.Type, ShouldEqual, "message")
			So(svc.args, ShouldResemble, []string{chatID, userID, "hello"})
		})

		Convey("Read marks carry the actor's side", func() {
			for client, isStaff := range map[*websocket.Conn]string{user: "false", staff: "true"} {
				reply := exchange(ctx, t, client, "read", `{"chat_id":"`+chatID+`","up_to":"`+msgID+`"}`)
				So(reply.Type, ShouldEqual, "read")
				So(reply.Data, ShouldResemble, map[string]any{"chat_id": chatID, "up_to": msgID, "count": float64(2)})
				So(svc.args, ShouldResemble, []string{chatID, msgID, userID, isStaff})
			}
		})

		Convey("Bad commands answer with an error and keep the connection", func() {
			for _, tc := range []struct {
				client      *websocket.Conn
				kind, data  string
				errorToShow string
			}{
				{user, "dance", `{}`, "unknown message type"},
				{user, "message", `"text"`, "invalid data"},
				{user, "read", `{"up_to":"` + msgID + `"}`, "support chat not found"},
				{staff, "message", `{"body":"x","chat_id":"nope"}`, "support chat not found"},
			} {
				reply := exchange(ctx, t, tc.client, tc.kind, tc.data)
				So(reply.Type, ShouldEqual, "error")
				So(reply.Error, ShouldEqual, tc.errorToShow)
			}
			So(svc.call, ShouldBeEmpty)
		})

		Convey("Only known service errors reach the client", func() {
			svc.err = fmt.Errorf("service.X: %w", supportdomain.ErrChatClosed)
			So(exchange(ctx, t, user, "message", `{"body":"x"}`).Error, ShouldEqual, "support chat is closed")

			svc.err = errors.New("pq: password authentication failed")
			So(exchange(ctx, t, user, "message", `{"body":"x"}`).Error, ShouldEqual, "internal error")
		})

		Convey("The eleventh message in the window is refused", func() {
			for range 10 {
				So(exchange(ctx, t, user, "message", `{"body":"x"}`).Type, ShouldEqual, "message")
			}
			So(exchange(ctx, t, user, "message", `{"body":"x"}`).Error, ShouldEqual, "too many messages")
		})
	})
}

func TestSocketConnectionLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	Convey("Given a user with five open sockets", t, func() {
		server := newServer(t, &mockService{})
		for range 5 {
			client := connect(ctx, t, server, "/api/v1/support/ws")
			So(exchange(ctx, t, client, "message", `{"body":"x"}`).Type, ShouldEqual, "message")
		}

		Convey("The sixth is told to try later", func() {
			_, _, err := connect(ctx, t, server, "/api/v1/support/ws").Read(ctx)
			So(websocket.CloseStatus(err), ShouldEqual, websocket.StatusTryAgainLater)
		})
	})
}

func TestSocketWithoutSession(t *testing.T) {
	Convey("Given a route wired without the socket middleware", t, func() {
		mux := http.NewServeMux()
		supportws.NewHandler(&mockService{}, ws.NewHub(), testutil.NewTestLogger()).RegisterRoutes(mux, alice.New(), alice.New())

		Convey("It answers 500 instead of panicking", func() {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/support/ws", http.NoBody)
			So(testutil.ServeHTTP(mux, r).Code, ShouldEqual, http.StatusInternalServerError)
		})
	})
}
