//go:build integration

package router

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	authdomain "learnflow_backend/internal/auth/domain"
	"learnflow_backend/internal/infrastructure/ws"
	"learnflow_backend/internal/shared/testutil"
	"learnflow_backend/internal/shared/tokens"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	. "github.com/smartystreets/goconvey/convey"
)

func dialSocket(ctx context.Context, t *testing.T, url string) *websocket.Conn {
	t.Helper()

	client, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	if resp.Body != nil {
		if err := resp.Body.Close(); err != nil {
			t.Log(err)
		}
	}
	t.Cleanup(func() { client.CloseNow() }) //nolint:errcheck,gosec // test cleanup

	return client
}

func TestSocketAuth_Integration(t *testing.T) {
	const trusted = "http://localhost:3000"

	Convey("Given the socket middlewares on real Redis", t, func() {
		route, redisInstance := newSmokeRouter(t)
		signer := tokens.NewTokens(smokeSecret, "", smokeIssuer, smokeAudience)
		userID := fmt.Sprintf("55555555-5555-4555-8555-%012d", time.Now().UnixNano()%1_000_000_000_000)
		tokenFor := func(role authdomain.UserRole) string {
			signed, err := signer.GenerateAccessToken(&authdomain.User{ID: userID, Role: role}, time.Minute)
			So(err, ShouldBeNil)
			return signed
		}
		t.Cleanup(func() {
			if err := redisInstance.ClearUserRoleRevoked(context.Background(), userID); err != nil {
				t.Logf("cleanup role mark: %v", err)
			}
		})

		greet := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			ws.Close(ws.SessionFromContext(r.Context()).Conn, route.App.Logger, r, websocket.StatusNormalClosure, "")
		})
		userServer := httptest.NewServer(route.AuthenticateUserSocket(greet))
		defer userServer.Close()
		staffServer := httptest.NewServer(route.AuthenticateStaffSocket(greet))
		defer staffServer.Close()

		Convey("A trusted origin with a good token gets through", func() {
			closed, _ := openSocket(t, userServer.URL, trusted, tokenFor(authdomain.UserRole("student")))
			So(closed, ShouldEqual, websocket.StatusNormalClosure)
		})

		Convey("A foreign origin is refused before the upgrade", func() {
			_, status := openSocket(t, userServer.URL, "https://evil.example", "")
			So(status, ShouldEqual, http.StatusForbidden)
		})

		Convey("The staff socket admits admins and subadmins only", func() {
			for _, role := range []authdomain.UserRole{authdomain.RoleAdmin, authdomain.RoleSubAdmin} {
				closed, _ := openSocket(t, staffServer.URL, trusted, tokenFor(role))
				So(closed, ShouldEqual, websocket.StatusNormalClosure)
			}
			closed, _ := openSocket(t, staffServer.URL, trusted, tokenFor(authdomain.UserRole("student")))
			So(closed, ShouldEqual, websocket.StatusPolicyViolation)
		})

		Convey("A revoked role closes the staff socket", func() {
			token := tokenFor(authdomain.RoleAdmin)
			So(redisInstance.RevokeUserRole(context.Background(), userID, time.Minute), ShouldBeNil)

			closed, _ := openSocket(t, staffServer.URL, trusted, token)
			So(closed, ShouldEqual, websocket.StatusPolicyViolation)
		})
	})
}

// chatUser creates a user with the role and removes everything the chat test leaves behind.
func chatUser(t *testing.T, role authdomain.UserRole) string {
	t.Helper()

	pool := testutil.NewTestPool(t)
	id := testutil.InsertRandomTestUser(t, pool)
	if _, err := pool.Exec(context.Background(), `UPDATE users SET role = $2 WHERE id = $1`, id, role); err != nil {
		t.Fatalf("set role: %v", err)
	}
	t.Cleanup(func() {
		for _, query := range []string{
			`DELETE FROM notifications WHERE payload_json->>'chat_id' IN (SELECT id::text FROM support_chats WHERE user_id = $1)`,
			`DELETE FROM support_messages WHERE chat_id IN (SELECT id FROM support_chats WHERE user_id = $1)`,
			`DELETE FROM support_chats WHERE user_id = $1`,
		} {
			if _, err := pool.Exec(context.Background(), query, id); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
	})

	return id
}

func TestSupportSocketFlow_Integration(t *testing.T) {
	Convey("Given the fully wired router, a user and an admin", t, func() {
		route, _ := newSmokeRouter(t)
		signer := tokens.NewTokens(smokeSecret, "", smokeIssuer, smokeAudience)
		server := httptest.NewServer(route.Router)
		defer server.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		go route.Relay.Run(ctx)
		<-route.Relay.Ready()

		open := func(path, userID string, role authdomain.UserRole) *chatSide {
			token, err := signer.GenerateAccessToken(&authdomain.User{ID: userID, Role: role}, time.Minute)
			So(err, ShouldBeNil)
			side := &chatSide{ctx: ctx, client: dialSocket(ctx, t, server.URL+path), token: token}
			So(side.client.Write(ctx, websocket.MessageText, fmt.Appendf(nil, `{"type":"auth","token":%q}`, token)), ShouldBeNil)
			return side
		}

		userID := chatUser(t, authdomain.RoleUser)
		adminID := chatUser(t, authdomain.RoleAdmin)
		user := open("/api/v1/support/ws", userID, authdomain.RoleUser)
		admin := open("/api/v1/admin/support/ws", adminID, authdomain.RoleAdmin)
		// An unknown command answers without touching data and proves that the connection is registered.
		for _, side := range []*chatSide{user, admin} {
			side.send("hello", `{}`)
			So(side.next()["type"], ShouldEqual, "error")
		}

		Convey("Messages, read marks and closing reach the other side", func() {
			user.send("message", `{"body":"the course does not open"}`)
			sent := data(user.next())
			So(data(admin.next())["id"], ShouldEqual, sent["id"])
			chatID := sent["chat_id"]

			admin.send("message", fmt.Sprintf(`{"chat_id":%q,"body":"reload the page"}`, chatID))
			replied := data(admin.next())
			So(data(user.next())["id"], ShouldEqual, replied["id"])

			user.send("read", fmt.Sprintf(`{"chat_id":%q,"up_to":%q}`, chatID, replied["id"]))
			So(data(user.next())["count"], ShouldEqual, float64(1))
			So(data(admin.next())["up_to"], ShouldEqual, replied["id"])

			closing := httptest.NewRequestWithContext(ctx, http.MethodPut,
				fmt.Sprintf("/api/v1/admin/support/chats/%s/status", chatID), strings.NewReader(`{"status":"closed"}`))
			closing.Header.Set("Authorization", "Bearer "+admin.token)
			So(serveRequest(route.Router, closing).Code, ShouldEqual, http.StatusOK)

			for _, side := range []*chatSide{user, admin} {
				event := side.next()
				So(event["type"], ShouldEqual, "status")
				So(data(event)["status"], ShouldEqual, "closed")
			}
		})
	})
}

type chatSide struct {
	ctx    context.Context
	client *websocket.Conn
	token  string
}

func (s *chatSide) send(kind, body string) {
	command := fmt.Appendf(nil, `{"type":%q,"token":%q,"data":%s}`, kind, s.token, body)
	So(s.client.Write(s.ctx, websocket.MessageText, command), ShouldBeNil)
}

func (s *chatSide) next() map[string]any {
	var frame map[string]any
	So(wsjson.Read(s.ctx, s.client, &frame), ShouldBeNil)

	return frame
}

func data(frame map[string]any) map[string]any {
	body, ok := frame["data"].(map[string]any)
	So(ok, ShouldBeTrue)

	return body
}
