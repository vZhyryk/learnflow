//go:build integration

package router

import (
	"context"
	"fmt"
	"learnflow_backend/cmd/api/app"
	authdomain "learnflow_backend/internal/auth/domain"
	redisinfra "learnflow_backend/internal/infrastructure/redis"
	"learnflow_backend/internal/shared/testutil"
	"learnflow_backend/internal/shared/tokens"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"
)

const (
	smokeSecret   = "router-smoke-secret-that-is-long-enough-32b"
	smokeIssuer   = "learnflow"
	smokeAudience = "learnflow-users"
)

func newSmokeRouter(t *testing.T) (*RouteHandler, *redisinfra.Instance) {
	t.Helper()

	client := testutil.NewTestRedisClient(t)
	redisInstance := redisinfra.NewInstance(client)

	a := &app.App{Logger: testutil.NewTestLogger(), DB: testutil.NewTestPool(t), Redis: redisInstance}
	a.Config.Secret.JWTSecret = smokeSecret
	a.Config.Secret.JWTIssuer = smokeIssuer
	a.Config.Secret.JWTAudience = smokeAudience
	a.Config.Timeouts.RequestTimeout = 5 * time.Second
	a.Config.Limiter.Enabled = false
	a.Config.Cors.TrustedOrigins = map[string]struct{}{"http://localhost:3000": {}}

	route, err := NewRouter(a)
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}

	return route, redisInstance
}

func serveAs(route *RouteHandler, method, path, bearer string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody)
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}

	return serveRequest(route.Router, r)
}

func serve(route *RouteHandler, path, bearer string) *httptest.ResponseRecorder {
	return serveAs(route, http.MethodGet, path, bearer)
}

func TestNewRouterSmoke_Integration(t *testing.T) {
	Convey("Given the fully wired router on real Postgres and Redis", t, func() {
		route, redisInstance := newSmokeRouter(t)
		signer := tokens.NewTokens(smokeSecret, "", smokeIssuer, smokeAudience)
		tokenFor := func(userID string, role authdomain.UserRole) string {
			signed, err := signer.GenerateAccessToken(&authdomain.User{ID: userID, Role: role}, time.Minute)
			So(err, ShouldBeNil)
			return signed
		}
		userID := fmt.Sprintf("11111111-1111-4111-8111-%012d", time.Now().UnixNano()%1_000_000_000_000)
		t.Cleanup(func() {
			if err := redisInstance.UnBlockUser(context.Background(), userID); err != nil {
				t.Logf("cleanup unblock: %v", err)
			}
		})

		Convey("The helper routes respond", func() {
			So(serve(route, "/health", "").Code, ShouldEqual, http.StatusOK)
			So(serve(route, "/readiness", "").Code, ShouldEqual, http.StatusOK)
		})

		Convey("/metrics is not served on the public mux", func() {
			So(serve(route, "/metrics", "").Code, ShouldEqual, http.StatusNotFound)
		})

		Convey("An unknown path returns 404", func() {
			So(serve(route, "/no-such-route", "").Code, ShouldEqual, http.StatusNotFound)
		})

		Convey("The admin users route requires a token", func() {
			So(serve(route, "/api/v1/admin/users", "").Code, ShouldEqual, http.StatusUnauthorized)
		})

		Convey("The admin users route rejects a student token with 403", func() {
			w := serve(route, "/api/v1/admin/users", tokenFor(userID, authdomain.UserRole("student")))

			So(w.Code, ShouldEqual, http.StatusForbidden)
		})

		Convey("The admin users route accepts an admin token", func() {
			w := serve(route, "/api/v1/admin/users", tokenFor(userID, authdomain.RoleAdmin))

			So(w.Code, ShouldEqual, http.StatusOK)
		})

		Convey("A blocked admin's still-valid token is rejected with 401 before the role check", func() {
			token := tokenFor(userID, authdomain.RoleAdmin)
			So(redisInstance.BlockUser(context.Background(), userID, time.Minute), ShouldBeNil)

			So(serve(route, "/api/v1/admin/users", token).Code, ShouldEqual, http.StatusUnauthorized)
		})
	})
}

func TestNewRouterRouteAuth_Integration(t *testing.T) {
	const bookingPath = "/v1/consultations/bookings/33333333-3333-4333-8333-333333333333"

	Convey("Given the fully wired router on real Postgres and Redis", t, func() {
		route, _ := newSmokeRouter(t)
		signer := tokens.NewTokens(smokeSecret, "", smokeIssuer, smokeAudience)
		subAdmin, err := signer.GenerateAccessToken(&authdomain.User{ID: "44444444-4444-4444-8444-444444444444", Role: authdomain.RoleSubAdmin}, time.Minute)
		So(err, ShouldBeNil)

		Convey("Routes of the history, notifications and consultations modules require a token", func() {
			for _, endpoint := range []struct{ method, path string }{
				{http.MethodGet, "/api/v1/history"},
				{http.MethodGet, "/api/v1/notifications"},
				{http.MethodPatch, "/api/v1/notifications/read"},
				{http.MethodGet, "/v1/consultations/bookings"},
				{http.MethodPut, bookingPath + "/confirm"},
			} {
				So(serveAs(route, endpoint.method, endpoint.path, "").Code, ShouldEqual, http.StatusUnauthorized)
			}
		})

		Convey("Admin-only booking actions reject a subadmin with 403", func() {
			for _, action := range []string{"/confirm", "/complete", "/no_show"} {
				So(serveAs(route, http.MethodPut, bookingPath+action, subAdmin).Code, ShouldEqual, http.StatusForbidden)
			}
			So(serveAs(route, http.MethodPut, "/v1/admin/consultations/bookings/33333333-3333-4333-8333-333333333333/cancel", subAdmin).Code, ShouldEqual, http.StatusForbidden)
		})

		Convey("Routes of the progress module require a token", func() {
			for _, endpoint := range []struct{ method, path string }{
				{http.MethodPost, "/api/v1/content/33333333-3333-4333-8333-333333333333/complete"},
				{http.MethodGet, "/api/v1/users/courses"},
				{http.MethodGet, "/api/v1/users/courses/go-backend"},
				{http.MethodGet, "/api/v1/admin/users/33333333-3333-4333-8333-333333333333/progress"},
			} {
				So(serveAs(route, endpoint.method, endpoint.path, "").Code, ShouldEqual, http.StatusUnauthorized)
			}
		})

		Convey("The per-user progress is open to a subadmin and closed to a student", func() {
			const path = "/api/v1/admin/users/33333333-3333-4333-8333-333333333333/progress"
			student, err := signer.GenerateAccessToken(&authdomain.User{ID: "55555555-5555-4555-8555-555555555555", Role: authdomain.UserRole("student")}, time.Minute)
			So(err, ShouldBeNil)

			So(serveAs(route, http.MethodGet, path, student).Code, ShouldEqual, http.StatusForbidden)
			So(serveAs(route, http.MethodGet, path, subAdmin).Code, ShouldEqual, http.StatusNotFound)
		})

		Convey("The admin consultations list is open to a subadmin", func() {
			code := serveAs(route, http.MethodPost, "/v1/admin/consultations/bookings", subAdmin).Code

			So(code, ShouldNotEqual, http.StatusUnauthorized)
			So(code, ShouldNotEqual, http.StatusForbidden)
		})
	})
}

func TestNewRouterSupportAuth_Integration(t *testing.T) {
	const chats = "/api/v1/admin/support/chats"

	Convey("Given the fully wired router and the support routes", t, func() {
		route, _ := newSmokeRouter(t)
		signer := tokens.NewTokens(smokeSecret, "", smokeIssuer, smokeAudience)
		subAdmin, err := signer.GenerateAccessToken(&authdomain.User{ID: "44444444-4444-4444-8444-444444444444", Role: authdomain.RoleSubAdmin}, time.Minute)
		So(err, ShouldBeNil)
		student, err := signer.GenerateAccessToken(&authdomain.User{ID: "55555555-5555-4555-8555-555555555555", Role: authdomain.UserRole("student")}, time.Minute)
		So(err, ShouldBeNil)

		Convey("They require a token and the staff ones reject a student", func() {
			for _, path := range []string{"/api/v1/support/chat", "/api/v1/support/chat/unread", "/api/v1/support/chats", chats} {
				So(serveAs(route, http.MethodGet, path, "").Code, ShouldEqual, http.StatusUnauthorized)
			}
			const chat = chats + "/33333333-3333-4333-8333-333333333333"
			So(serveAs(route, http.MethodGet, chats, student).Code, ShouldEqual, http.StatusForbidden)
			So(serveAs(route, http.MethodGet, chat+"/messages", student).Code, ShouldEqual, http.StatusForbidden)
			So(serveAs(route, http.MethodPut, chat+"/status", student).Code, ShouldEqual, http.StatusForbidden)
			So(serveAs(route, http.MethodGet, chats, subAdmin).Code, ShouldEqual, http.StatusOK)
			So(serveAs(route, http.MethodGet, "/api/v1/support/chat", student).Code, ShouldEqual, http.StatusOK)
		})
	})
}
