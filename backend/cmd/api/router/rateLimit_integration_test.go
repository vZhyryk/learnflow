//go:build integration

package router

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	authhttp "learnflow_backend/internal/auth/transport/http"
	redisinfra "learnflow_backend/internal/infrastructure/redis"
	"learnflow_backend/internal/shared/testutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"
)

func newTestRealRedisRouteHandler(t *testing.T) *RouteHandler {
	t.Helper()

	client := testutil.NewTestRedisClient(t)

	route := newTestRouteHandler()
	route.App.Redis = redisinfra.NewInstance(client)
	route.App.Config.Limiter.Enabled = true

	return route
}

func postJSON(handler http.Handler, remoteAddr, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", strings.NewReader(body))
	r.RemoteAddr = remoteAddr

	return serveRequest(handler, r)
}

func passThenLimit(handler http.Handler, remoteAddr, body string, allowed int) {
	for i := 0; i < allowed; i++ {
		So(postJSON(handler, remoteAddr, body).Code, ShouldEqual, http.StatusOK)
	}

	So(postJSON(handler, remoteAddr, body).Code, ShouldEqual, http.StatusTooManyRequests)
}

// uniqueTestAddr derives the octets from the microsecond clock, so a repeated run gets a fresh address and does not
// inherit limiter buckets that live in the shared Redis for up to two hours. Seeds closer than 1000 ns map to one address.
func uniqueTestAddr(seed int64) string {
	n := seed / 1000

	return fmt.Sprintf("10.%d.%d.%d:4321", (n>>16)&255, (n>>8)&255, n&255)
}

type rateLimitFixture struct {
	route   *RouteHandler
	chains  authhttp.AuthRouteChains
	suffix  int64
	ip      string
	gotBody string
	echo    http.Handler
}

func newRateLimitFixture(t *testing.T) *rateLimitFixture {
	t.Helper()

	route := newTestRealRedisRouteHandler(t)
	chains, _ := route.buildChains()
	f := &rateLimitFixture{route: route, chains: chains, suffix: time.Now().UnixNano()}
	f.ip = uniqueTestAddr(f.suffix)
	f.echo = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		f.gotBody = string(raw)
		w.WriteHeader(http.StatusOK)
	})

	return f
}

func TestRateLimitedChainsPerKey_Integration(t *testing.T) {
	Convey("Given the auth chains with the limiter enabled on real Redis", t, func() {
		f := newRateLimitFixture(t)

		Convey("When the same IP and email hit the password-reset chain, 2 requests pass and the 3rd is limited with 429", func() {
			body := fmt.Sprintf(`{"email":"ada-%d@example.com"}`, f.suffix)
			handler := f.chains.PassReset.Then(f.echo)

			first := postJSON(handler, f.ip, body)
			second := postJSON(handler, f.ip, body)
			third := postJSON(handler, f.ip, body)

			So(first.Code, ShouldEqual, http.StatusOK)
			So(f.gotBody, ShouldEqual, body)
			So(second.Code, ShouldEqual, http.StatusOK)
			So(third.Code, ShouldEqual, http.StatusTooManyRequests)
		})

		Convey("When another email hits the same chain from the same IP, it has its own bucket", func() {
			handler := f.chains.PassReset.Then(f.echo)

			a := postJSON(handler, f.ip, fmt.Sprintf(`{"email":"a-%d@example.com"}`, f.suffix))
			b := postJSON(handler, f.ip, fmt.Sprintf(`{"email":"b-%d@example.com"}`, f.suffix))

			So(a.Code, ShouldEqual, http.StatusOK)
			So(b.Code, ShouldEqual, http.StatusOK)
		})

		Convey("When the email verify chain sees the same token, 3 requests pass and the 4th is limited", func() {
			body := fmt.Sprintf(`{"token":"tok-%d"}`, f.suffix)
			handler := f.chains.EmailVerify.Then(f.echo)

			passThenLimit(handler, f.ip, body, 3)
		})
	})
}

func TestRateLimitedChainsLogin_Integration(t *testing.T) {
	Convey("Given the login chain with the limiter enabled on real Redis", t, func() {
		f := newRateLimitFixture(t)

		Convey("When the login chain is hit with the same IP and email, 5 requests pass and the 6th is limited", func() {
			body := fmt.Sprintf(`{"email":"login-%d@example.com"}`, f.suffix)
			handler := f.chains.Login.Then(f.echo)

			passThenLimit(handler, f.ip, body, 5)
		})

		Convey("When the login email differs only by case or spaces, the variants share one bucket", func() {
			handler := f.chains.Login.Then(f.echo)
			variants := []string{
				fmt.Sprintf("case-%d@example.com", f.suffix),
				fmt.Sprintf("CASE-%d@Example.com", f.suffix),
				fmt.Sprintf(" Case-%d@example.com ", f.suffix),
				fmt.Sprintf("case-%d@EXAMPLE.COM", f.suffix),
				fmt.Sprintf("CASE-%d@example.com", f.suffix),
			}

			for _, email := range variants {
				So(postJSON(handler, f.ip, fmt.Sprintf(`{"email":%q}`, email)).Code, ShouldEqual, http.StatusOK)
			}

			So(postJSON(handler, f.ip, fmt.Sprintf(`{"email":"Case-%d@example.com"}`, f.suffix)).Code, ShouldEqual, http.StatusTooManyRequests)
		})

		Convey("When one IP tries many different emails on the login chain, the IP-only bucket stops it after 20", func() {
			otherIP := uniqueTestAddr(f.suffix + 1000)
			So(otherIP, ShouldNotEqual, f.ip)
			handler := f.chains.Login.Then(f.echo)

			for i := 0; i < 20; i++ {
				body := fmt.Sprintf(`{"email":"spray-%d-%d@example.com"}`, f.suffix, i)
				So(postJSON(handler, otherIP, body).Code, ShouldEqual, http.StatusOK)
			}

			So(postJSON(handler, otherIP, fmt.Sprintf(`{"email":"spray-%d-last@example.com"}`, f.suffix)).Code, ShouldEqual, http.StatusTooManyRequests)
		})
	})
}

func TestRateLimitedChainsFailClosed_Integration(t *testing.T) {
	Convey("Given the auth chains with the limiter enabled", t, func() {
		f := newRateLimitFixture(t)

		Convey("When Redis is unreachable, the limiter fails closed with 500", func() {
			f.route.App.Redis = testutil.UnreachableRedisInstance()

			chains, _ := f.route.buildChains()
			w := postJSON(chains.Register.Then(f.echo), f.ip, `{}`)

			So(w.Code, ShouldEqual, http.StatusInternalServerError)
			So(f.gotBody, ShouldBeEmpty)
		})
	})
}

func TestReadiness_Integration(t *testing.T) {
	type readiness struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	call := func(route *RouteHandler) (int, readiness) {
		w, r := newTestRequest("/readiness")
		route.Readiness(w, r)

		var body readiness
		So(json.Unmarshal(w.Body.Bytes(), &body), ShouldBeNil)

		return w.Code, body
	}

	Convey("Readiness against real Postgres and Redis", t, func() {
		route := newTestRealRedisRouteHandler(t)
		route.App.DB = testutil.NewTestPool(t)

		Convey("When both are reachable, it reports ready", func() {
			code, body := call(route)

			So(code, ShouldEqual, http.StatusOK)
			So(body.Status, ShouldEqual, "ready")
		})

		Convey("When Redis is unreachable, it reports 503 with reason redis", func() {
			route.App.Redis = testutil.UnreachableRedisInstance()

			code, body := call(route)

			So(code, ShouldEqual, http.StatusServiceUnavailable)
			So(body, ShouldResemble, readiness{Status: "unavailable", Reason: "redis"})
		})

		Convey("When the database pool is closed, it reports 503 with reason database", func() {
			route.App.DB = testutil.NewTestPool(t)
			route.App.DB.Close()

			code, body := call(route)

			So(code, ShouldEqual, http.StatusServiceUnavailable)
			So(body, ShouldResemble, readiness{Status: "unavailable", Reason: "database"})
		})
	})
}

func TestHelperRoutesLimiting_Integration(t *testing.T) {
	Convey("Given the helper routes with the limiter enabled on real Redis", t, func() {
		route := newTestRealRedisRouteHandler(t)
		route.App.DB = testutil.NewTestPool(t)
		route.App.Config.Limiter.Rps, route.App.Config.Limiter.Burst = 100, 100
		mux := http.NewServeMux()
		chains, _ := route.buildChains()
		route.registerHelperRoutes(mux, chains.Static)
		addr := uniqueTestAddr(time.Now().UnixNano())
		get := func(path string) int {
			r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, http.NoBody)
			r.RemoteAddr = addr

			return serveRequest(mux, r).Code
		}

		Convey("When /readiness is hit repeatedly from one IP, the burst of 5 passes and the next call is limited", func() {
			for i := 0; i < 5; i++ {
				So(get("/readiness"), ShouldEqual, http.StatusOK)
			}

			So(get("/readiness"), ShouldEqual, http.StatusTooManyRequests)
		})

		Convey("The cheap /health probe is not limited by that bucket", func() {
			for i := 0; i < 10; i++ {
				So(get("/health"), ShouldEqual, http.StatusOK)
			}
		})

		Convey("An unknown path is answered with the JSON 404 through the standard chain", func() {
			So(get("/no-such-route"), ShouldEqual, http.StatusNotFound)
		})
	})
}
