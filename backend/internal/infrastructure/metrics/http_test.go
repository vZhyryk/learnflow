package metrics

import (
	"testing"

	"learnflow_backend/internal/shared/testutil"

	"github.com/prometheus/client_golang/prometheus"
	. "github.com/smartystreets/goconvey/convey"
)

func TestRouteLabel(t *testing.T) {
	Convey("Given a ServeMux pattern", t, func() {
		So(RouteLabel("GET /v1/consultations/bookings/{id}"), ShouldEqual, "/v1/consultations/bookings/{id}")
		So(RouteLabel("/"), ShouldEqual, "/")
		So(RouteLabel("POST /api/v1/auth/login"), ShouldEqual, "/api/v1/auth/login")
		So(RouteLabel(""), ShouldEqual, "unmatched")
	})
}

func TestHTTPMetrics(t *testing.T) {
	Convey("Given HTTP metrics on a fresh registry", t, func() {
		reg := prometheus.NewRegistry()
		m := NewHTTPMetrics(reg)

		Convey("A request is in flight until it ends, then it is counted by method, route and status", func() {
			end := m.Begin()
			during, _ := testutil.MetricValue(t, reg, "http_requests_in_flight", nil)

			end("GET", "GET /v1/items/{id}", 404)
			after, _ := testutil.MetricValue(t, reg, "http_requests_in_flight", nil)
			counted, _ := testutil.MetricValue(t, reg, "http_requests_total", map[string]string{"method": "GET", "route": "/v1/items/{id}", "status": "404"})
			observed, _ := testutil.MetricValue(t, reg, "http_request_duration_seconds", map[string]string{"method": "GET", "route": "/v1/items/{id}"})

			So(during, ShouldEqual, 1)
			So(after, ShouldEqual, 0)
			So(counted, ShouldEqual, 1)
			So(observed, ShouldEqual, 1)
		})

		Convey("A request no pattern matched gets the unmatched route", func() {
			m.Begin()("POST", "", 500)

			counted, _ := testutil.MetricValue(t, reg, "http_requests_total", map[string]string{"route": "unmatched", "status": "500"})
			So(counted, ShouldEqual, 1)
		})
	})

	Convey("Given no HTTP metrics (a nil receiver)", t, func() {
		var m *HTTPMetrics

		Convey("Begin and its end function record nothing and do not panic", func() {
			// Nothing to assert beyond "this does not panic": the router calls this on every request.
			m.Begin()("GET", "GET /x", 200)
		})
	})
}
