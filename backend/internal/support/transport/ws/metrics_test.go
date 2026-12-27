package supportws_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"learnflow_backend/internal/infrastructure/metrics"
	"learnflow_backend/internal/infrastructure/ws"
	"learnflow_backend/internal/shared/testutil"
	supportws "learnflow_backend/internal/support/transport/ws"

	"github.com/coder/websocket"
	"github.com/justinas/alice"
	"github.com/prometheus/client_golang/prometheus"
	. "github.com/smartystreets/goconvey/convey"
)

// eventually polls until the metric has want, because a disconnect is recorded after the client sees it.
func eventually(t *testing.T, reg *prometheus.Registry, name string, labels map[string]string, want float64) bool {
	t.Helper()

	for range 100 {
		if got, ok := testutil.MetricValue(t, reg, name, labels); ok && got == want {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func TestHandlerMetrics(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	Convey("Given a handler with metrics", t, func() {
		reg := prometheus.NewRegistry()
		mux := http.NewServeMux()
		supportws.NewHandler(&mockService{}, ws.NewHub(), testutil.NewTestLogger()).
			WithMetrics(metrics.NewSocketMetrics(reg)).
			RegisterRoutes(mux, alice.New(session), alice.New(session))
		client := connect(ctx, t, serveMux(t, mux), "/api/v1/support/ws")
		user := map[string]string{"audience": "user"}
		command := func(kind, result string) map[string]string {
			return map[string]string{"audience": "user", "type": kind, "result": result}
		}

		Convey("Commands and the connection are counted until the client leaves", func() {
			exchange(ctx, t, client, "message", `{"body":"x"}`)
			exchange(ctx, t, client, "made-up", `{}`)

			So(eventually(t, reg, "support_ws_connections", user, 1), ShouldBeTrue)
			So(eventually(t, reg, "support_ws_commands_total", command("message", "ok"), 1), ShouldBeTrue)
			So(eventually(t, reg, "support_ws_commands_total", command("other", "error"), 1), ShouldBeTrue)

			So(client.Close(websocket.StatusNormalClosure, ""), ShouldBeNil)
			So(eventually(t, reg, "support_ws_connections", user, 0), ShouldBeTrue)
			So(eventually(t, reg, "support_ws_disconnects_total", map[string]string{"audience": "user", "reason": "client"}, 1), ShouldBeTrue)
		})
	})
}
