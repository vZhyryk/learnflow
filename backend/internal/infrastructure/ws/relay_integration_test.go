//go:build integration

package ws

import (
	"context"
	"testing"
	"time"

	redisinfra "learnflow_backend/internal/infrastructure/redis"
	"learnflow_backend/internal/shared/testutil"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	. "github.com/smartystreets/goconvey/convey"
)

func TestTwoReplicas_Integration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	Convey("Given two replicas sharing one Redis", t, func() {
		client := testutil.NewTestRedisClient(t)
		replica := func() (*Hub, *Relay) {
			hub := NewHub()
			relay := NewRelay(hub, redisinfra.NewInstance(client), testutil.NewTestLogger(), nil)
			go relay.Run(ctx)
			<-relay.Ready()
			return hub, relay
		}
		_, first := replica()
		second, _ := replica()
		member := hubMember(ctx, t, second, "user-1", false)
		var got ServerMessage
		So(wsjson.Read(ctx, member, &got), ShouldBeNil)

		Convey("A message published by one reaches a connection of the other", func() {
			So(first.Publish(ctx, "user-1", ServerMessage{Type: "message", Data: "hi"}, ""), ShouldBeNil)

			So(wsjson.Read(ctx, member, &got), ShouldBeNil)
			So(got.Type, ShouldEqual, "message")
			So(got.Data, ShouldEqual, "hi")
		})

		Convey("Losing the subscription disconnects the clients so that they catch up", func() {
			So(client.ClientKillByFilter(ctx, "TYPE", "pubsub").Err(), ShouldBeNil)

			So(lastStatus(ctx, member), ShouldEqual, websocket.StatusTryAgainLater)
		})
	})
}
