package metrics

import "github.com/prometheus/client_golang/prometheus"

// SocketMetrics holds the support chat socket metrics. Every method is safe on a nil receiver.
type SocketMetrics struct {
	connections *prometheus.GaugeVec
	commands    *prometheus.CounterVec
	disconnects *prometheus.CounterVec
	publishFail prometheus.Counter
	relayLast   prometheus.Gauge
}

// NewSocketMetrics creates the socket metrics and registers them with reg.
func NewSocketMetrics(reg prometheus.Registerer) *SocketMetrics {
	m := &SocketMetrics{
		connections: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "support_ws_connections", Help: "Open support chat sockets, by audience.",
		}, []string{"audience"}),
		commands: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "support_ws_commands_total", Help: "Commands received over support chat sockets, by audience, type and result.",
		}, []string{"audience", "type", "result"}),
		disconnects: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "support_ws_disconnects_total", Help: "Support chat sockets that ended, by audience and reason.",
		}, []string{"audience", "reason"}),
		publishFail: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "support_ws_publish_failures_total", Help: "Support chat events that could not be published to the other replicas.",
		}),
		relayLast: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "support_ws_relay_last_received_timestamp_seconds",
			Help: "When this replica last received anything from the bus, heartbeats included.",
		}),
	}
	reg.MustRegister(m.connections, m.commands, m.disconnects, m.publishFail, m.relayLast)

	return m
}

// Connected counts an open socket and returns the function that records how it ended.
func (m *SocketMetrics) Connected(audience string) (closed func(reason string)) {
	if m == nil {
		return func(string) {}
	}

	m.connections.WithLabelValues(audience).Inc()

	return func(reason string) {
		m.connections.WithLabelValues(audience).Dec()
		m.Disconnected(audience, reason)
	}
}

// Disconnected counts a socket that ended.
func (m *SocketMetrics) Disconnected(audience, reason string) {
	if m == nil {
		return
	}
	m.disconnects.WithLabelValues(audience, reason).Inc()
}

// Results of a socket command; only CommandFailed is the server's fault.
const (
	CommandOK       = "ok"
	CommandRejected = "rejected"
	CommandFailed   = "error"
)

// Command counts one command; kind and result must come from a fixed set, never straight from the client.
func (m *SocketMetrics) Command(audience, kind, result string) {
	if m == nil {
		return
	}
	m.commands.WithLabelValues(audience, kind, result).Inc()
}

// PublishFailed counts a chat event that reached no socket because publishing it failed.
func (m *SocketMetrics) PublishFailed() {
	if m == nil {
		return
	}
	m.publishFail.Inc()
}

// RelayReceived records that the subscription of this replica has just delivered something.
func (m *SocketMetrics) RelayReceived() {
	if m == nil {
		return
	}
	m.relayLast.SetToCurrentTime()
}
