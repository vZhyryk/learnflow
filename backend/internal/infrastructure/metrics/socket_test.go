package metrics

import (
	"testing"

	"learnflow_backend/internal/shared/testutil"

	"github.com/prometheus/client_golang/prometheus"
	. "github.com/smartystreets/goconvey/convey"
)

func TestSocketMetrics(t *testing.T) {
	Convey("Given socket metrics", t, func() {
		reg := prometheus.NewRegistry()
		m := NewSocketMetrics(reg)
		value := func(name string, labels map[string]string) float64 {
			got, ok := testutil.MetricValue(t, reg, name, labels)
			So(ok, ShouldBeTrue)
			return got
		}

		Convey("Connections, commands and disconnects are counted", func() {
			closeFirst := m.Connected("user")
			m.Connected("user")
			closeFirst("slow")
			m.Command("staff", "message", CommandOK)
			m.Command("staff", "read", CommandFailed)

			So(value("support_ws_connections", map[string]string{"audience": "user"}), ShouldEqual, 1)
			So(value("support_ws_disconnects_total", map[string]string{"audience": "user", "reason": "slow"}), ShouldEqual, 1)
			So(value("support_ws_commands_total", map[string]string{"audience": "staff", "type": "message", "result": "ok"}), ShouldEqual, 1)
			So(value("support_ws_commands_total", map[string]string{"audience": "staff", "type": "read", "result": "error"}), ShouldEqual, 1)
		})

		Convey("A nil receiver records nothing", func() {
			var none *SocketMetrics
			none.Connected("user")("client")
			none.Disconnected("user", "client")
			none.Command("user", "message", CommandOK)
		})
	})
}
