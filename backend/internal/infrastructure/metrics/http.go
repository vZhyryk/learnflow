package metrics

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// unmatchedRoute is the route label of a request no route pattern matched.
const unmatchedRoute = "unmatched"

var httpBuckets = []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10}

// HTTPMetrics holds the Prometheus metrics of the HTTP API. Every method is safe on a nil receiver.
type HTTPMetrics struct {
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
	inFlight prometheus.Gauge
}

// NewHTTPMetrics creates the HTTP metrics and registers them with reg.
func NewHTTPMetrics(reg prometheus.Registerer) *HTTPMetrics {
	m := &HTTPMetrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total", Help: "HTTP requests handled, by method, route pattern and status.",
		}, []string{"method", "route", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "http_request_duration_seconds", Help: "HTTP request duration, by method and route pattern.", Buckets: httpBuckets,
		}, []string{"method", "route"}),
		inFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "http_requests_in_flight", Help: "HTTP requests being handled right now.",
		}),
	}
	reg.MustRegister(m.requests, m.duration, m.inFlight)

	return m
}

// Begin marks a request as in flight and returns the function that records it once it is finished.
func (m *HTTPMetrics) Begin() (end func(method, pattern string, status int)) {
	if m == nil {
		return func(string, string, int) {}
	}

	start := time.Now()
	m.inFlight.Inc()

	return func(method, pattern string, status int) {
		m.inFlight.Dec()

		route := RouteLabel(pattern)
		method = methodLabel(method)
		m.requests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
		m.duration.WithLabelValues(method, route).Observe(time.Since(start).Seconds())
	}
}

// methodLabel keeps the method label bounded: a client may send any token as a method.
func methodLabel(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return method
	default:
		return "other"
	}
}

// RouteLabel turns a ServeMux pattern ("GET /v1/items/{id}") into the low-cardinality route label ("/v1/items/{id}").
func RouteLabel(pattern string) string {
	if pattern == "" {
		return unmatchedRoute
	}

	if _, path, found := strings.Cut(pattern, " "); found {
		return path
	}

	return pattern
}
