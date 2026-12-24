package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"learnflow_backend/internal/infrastructure/metrics"
	"learnflow_backend/internal/shared/testutil"

	"github.com/prometheus/client_golang/prometheus"
	. "github.com/smartystreets/goconvey/convey"
)

func TestRequestMetrics(t *testing.T) {
	Convey("Given a route handler with HTTP metrics and a mux behind the standard chain", t, func() {
		reg := prometheus.NewRegistry()
		route := newTestRouteHandler()
		route.App.Metrics = metrics.NewHTTPMetrics(reg)

		mux := http.NewServeMux()
		chain := route.SetChain()
		mux.Handle("GET /v1/items/{id}", chain.ThenFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) }))
		mux.Handle("GET /v1/boom", chain.ThenFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
		mux.Handle("/", chain.ThenFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }))

		serve := func(method, path string) int {
			req := httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody)

			return serveRequest(mux, req).Code
		}

		Convey("A request is counted under its route pattern, not its path, with its status", func() {
			So(serve(http.MethodGet, "/v1/items/42"), ShouldEqual, http.StatusAccepted)
			So(serve(http.MethodGet, "/v1/items/43"), ShouldEqual, http.StatusAccepted)

			counted, _ := testutil.MetricValue(t, reg, "http_requests_total", map[string]string{"method": "GET", "route": "/v1/items/{id}", "status": "202"})
			timed, _ := testutil.MetricValue(t, reg, "http_request_duration_seconds", map[string]string{"method": "GET", "route": "/v1/items/{id}"})
			inFlight, _ := testutil.MetricValue(t, reg, "http_requests_in_flight", nil)
			So(counted, ShouldEqual, 2)
			So(timed, ShouldEqual, 2)
			So(inFlight, ShouldEqual, 0)
		})

		Convey("A recovered panic is counted as the 500 it became", func() {
			So(serve(http.MethodGet, "/v1/boom"), ShouldEqual, http.StatusInternalServerError)

			counted, _ := testutil.MetricValue(t, reg, "http_requests_total", map[string]string{"route": "/v1/boom", "status": "500"})
			So(counted, ShouldEqual, 1)
		})

		Convey("Unknown paths all land in the catch-all route, so the label set stays small", func() {
			serve(http.MethodGet, "/no/such/page")
			serve(http.MethodGet, "/another/one")

			counted, _ := testutil.MetricValue(t, reg, "http_requests_total", map[string]string{"route": "/", "status": "404"})
			So(counted, ShouldEqual, 2)
		})
	})

	Convey("Given the middleware used without a mux", t, func() {
		reg := prometheus.NewRegistry()
		route := newTestRouteHandler()
		route.App.Metrics = metrics.NewHTTPMetrics(reg)

		Convey("A request with no route pattern is counted as unmatched", func() {
			w, r := newTestRequest("/direct")

			route.RequestMetrics(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })).ServeHTTP(w, r)

			counted, _ := testutil.MetricValue(t, reg, "http_requests_total", map[string]string{"route": "unmatched", "status": "418"})
			So(counted, ShouldEqual, 1)
		})
	})

	Convey("Given a route handler without metrics", t, func() {
		route := newTestRouteHandler()

		Convey("The middleware passes the request through", func() {
			w, r := newTestRequest("/direct")

			route.RequestMetrics(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })).ServeHTTP(w, r)

			So(w.Code, ShouldEqual, http.StatusOK)
		})
	})
}
