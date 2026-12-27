package router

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

	"github.com/coder/websocket"
	. "github.com/smartystreets/goconvey/convey"
)

// openSocket authenticates and returns the close status the server answered with, or the handshake's HTTP status.
func openSocket(t *testing.T, url, origin, token string) (closed websocket.StatusCode, status int) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http"),
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{origin}}})
	if resp != nil {
		status = resp.StatusCode
		if resp.Body != nil {
			if closeErr := resp.Body.Close(); closeErr != nil {
				t.Log(closeErr)
			}
		}
	}
	if err != nil {
		return 0, status
	}
	defer client.CloseNow() //nolint:errcheck // test cleanup

	message := fmt.Sprintf(`{"type":"auth","token":%q}`, token)
	if err := client.Write(ctx, websocket.MessageText, []byte(message)); err != nil {
		t.Fatalf("write: %v", err)
	}
	_, _, readErr := client.Read(ctx)

	return websocket.CloseStatus(readErr), status
}

func TestVerifyToken(t *testing.T) {
	Convey("Given the shared token check without a reachable Redis", t, func() {
		route := newTestRouteHandler()
		token, err := route.token.GenerateAccessToken(&authdomain.User{ID: "user-1", Role: authdomain.RoleAdmin}, time.Minute)
		So(err, ShouldBeNil)

		Convey("A bad token is reported before Redis is asked", func() {
			for _, verify := range []func(context.Context, string) (authdomain.Identity, bool, error){route.VerifyToken, route.verifyStaffToken} {
				_, blocked, err := verify(t.Context(), "not-a-token")
				So(err, ShouldEqual, authdomain.ErrInvalidToken)
				So(blocked, ShouldBeFalse)
			}
		})

		Convey("An expired token is told apart from a bad one", func() {
			expired, err := route.token.GenerateAccessToken(&authdomain.User{ID: "user-1"}, -time.Minute)
			So(err, ShouldBeNil)

			_, _, err = route.VerifyToken(t.Context(), expired)
			So(errors.Is(err, authdomain.ErrTokenExpired), ShouldBeTrue)
			So(errors.Is(err, authdomain.ErrInvalidToken), ShouldBeTrue)
		})

		Convey("A good token returns its identity together with the Redis error", func() {
			id, _, err := route.VerifyToken(t.Context(), token)
			So(err, ShouldNotBeNil)
			So(id.User.ID, ShouldEqual, "user-1")
			So(id.User.Role, ShouldEqual, authdomain.RoleAdmin)
			So(id.JTI, ShouldNotBeEmpty)
			So(id.ExpiresAt, ShouldHappenAfter, time.Now())
		})
	})
}

func TestSocketMiddleware(t *testing.T) {
	const trusted = "https://trusted.example"

	Convey("Given the socket middleware without a reachable Redis", t, func() {
		route := newTestRouteHandler()
		route.App.Config.Cors.TrustedOrigins = map[string]struct{}{trusted: {}}
		reached := false
		server := httptest.NewServer(route.AuthenticateUserSocket(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			reached = true
		})))
		defer server.Close()

		Convey("A foreign origin and a plain request are refused before the upgrade", func() {
			_, status := openSocket(t, server.URL, "https://evil.example", "")
			So(status, ShouldEqual, http.StatusForbidden)

			_, r := newTestRequest("/ws")
			So(serveRequest(route.AuthenticateStaffSocket(http.NotFoundHandler()), r).Code, ShouldEqual, http.StatusUpgradeRequired)
			So(reached, ShouldBeFalse)
		})

		Convey("A bad token closes as unauthorized", func() {
			closed, _ := openSocket(t, server.URL, trusted, "not-a-token")
			So(closed, ShouldEqual, websocket.StatusPolicyViolation)
			So(reached, ShouldBeFalse)
		})

		Convey("An unreachable blocklist asks to retry instead of logging out", func() {
			token, err := route.token.GenerateAccessToken(&authdomain.User{ID: "user-1"}, time.Minute)
			So(err, ShouldBeNil)

			closed, _ := openSocket(t, server.URL, trusted, token)
			So(closed, ShouldEqual, websocket.StatusTryAgainLater)
			So(reached, ShouldBeFalse)
		})
	})
}

func TestCheckRole(t *testing.T) {
	Convey("Given the role rule shared by REST and sockets", t, func() {
		route := newTestRouteHandler()

		Convey("A role outside the list is refused before Redis is asked", func() {
			_, err := route.checkRole(t.Context(), &authdomain.User{ID: "u", Role: authdomain.RoleUser}, staffRoles)
			So(err, ShouldEqual, errRoleForbidden)
		})

		Convey("An allowed role is checked for revocation", func() {
			for _, role := range staffRoles {
				_, err := route.checkRole(t.Context(), &authdomain.User{ID: "u", Role: role}, staffRoles)
				So(err, ShouldNotBeNil)
				So(err, ShouldNotEqual, errRoleForbidden)
			}
		})
	})
}
