package supportws_test

import (
	"context"
	"fmt"
	"learnflow_backend/internal/infrastructure/metrics"
	"net/http"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"learnflow_backend/internal/infrastructure/ws"
	"learnflow_backend/internal/shared/testutil"
	supportdomain "learnflow_backend/internal/support/domain"
	supportws "learnflow_backend/internal/support/transport/ws"

	"github.com/coder/websocket/wsjson"
	"github.com/justinas/alice"
	. "github.com/smartystreets/goconvey/convey"
)

func TestBroadcasterReachesTheOtherSide(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	Convey("Given a user and a staff socket on one hub", t, func() {
		hub := ws.NewHub()
		mux := http.NewServeMux()
		supportws.NewHandler(&mockService{}, hub, testutil.NewTestLogger(), nil).RegisterRoutes(mux, alice.New(session), alice.New(session))
		server := serveMux(t, mux)
		user := connect(ctx, t, server, "/api/v1/support/ws")
		staff := connect(ctx, t, server, "/api/v1/admin/support/ws")
		// A reply proves that the connection is registered.
		So(exchange(ctx, t, user, "message", `{"body":"x"}`).Type, ShouldEqual, "message")
		So(exchange(ctx, t, staff, "message", `{"body":"x","chat_id":"`+chatID+`"}`).Type, ShouldEqual, "message")

		Convey("Each kind of event arrives with its data on both sides", func() {
			broadcaster := supportws.NewBroadcaster(&hubRelay{hub: hub}, testutil.NewTestLogger(), nil)
			for _, event := range []supportdomain.Event{
				{Type: supportdomain.EventMessage, Message: &supportdomain.Message{ID: msgID}},
				{Type: supportdomain.EventRead, Read: &supportdomain.ReadReceipt{ChatID: chatID}},
				{Type: supportdomain.EventStatus, Status: &supportdomain.StatusChange{ChatID: chatID, Status: supportdomain.ChatClosed}},
			} {
				event.ChatUserID = userID
				broadcaster.Broadcast(ctx, event)

				var toUser, toStaff ws.ServerMessage
				So(wsjson.Read(ctx, user, &toUser), ShouldBeNil)
				So(wsjson.Read(ctx, staff, &toStaff), ShouldBeNil)
				So(toUser.Type, ShouldEqual, string(event.Type))
				So(toUser.Data, ShouldNotBeNil)
				So(toStaff, ShouldResemble, toUser)
			}
		})
	})
}

// hubRelay delivers straight to one hub, as a single replica would after the bus round trip.
type hubRelay struct {
	hub *ws.Hub
	err error
}

func (r *hubRelay) Publish(ctx context.Context, userID string, msg ws.ServerMessage, except string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("publish: %w", err)
	}
	if r.err == nil {
		r.hub.Broadcast(userID, msg, except)
	}
	return r.err
}

func TestBroadcasterOutlivesTheRequest(t *testing.T) {
	Convey("Given a request that is already cancelled, the event is still published", t, func() {
		reg := prometheus.NewRegistry()
		broadcaster := supportws.NewBroadcaster(&hubRelay{hub: ws.NewHub()}, testutil.NewTestLogger(), metrics.NewSocketMetrics(reg))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		broadcaster.Broadcast(ctx, supportdomain.Event{Type: supportdomain.EventStatus})

		failures, ok := testutil.MetricValue(t, reg, "support_ws_publish_failures_total", nil)
		So(ok, ShouldBeTrue)
		So(failures, ShouldEqual, 0)
	})
}

func TestBroadcasterPublishFailure(t *testing.T) {
	Convey("Given an unreachable bus, broadcasting is logged and counted", t, func() {
		relay := &hubRelay{err: testutil.ErrRedisUnavailable}
		reg := prometheus.NewRegistry()
		broadcaster := supportws.NewBroadcaster(relay, testutil.NewTestLogger(), metrics.NewSocketMetrics(reg))

		broadcaster.Broadcast(context.Background(), supportdomain.Event{Type: supportdomain.EventStatus})

		failures, ok := testutil.MetricValue(t, reg, "support_ws_publish_failures_total", nil)
		So(ok, ShouldBeTrue)
		So(failures, ShouldEqual, 1)
	})
}
