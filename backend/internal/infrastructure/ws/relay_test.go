package ws

import (
	"context"
	"encoding/json"
	"testing"

	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

// memoryBus hands every published payload straight to the subscriber.
type memoryBus struct {
	err        error
	subscribed func()
	receive    func([]byte)
}

func (b *memoryBus) Publish(_ context.Context, _ string, payload []byte) error {
	if b.err == nil {
		b.receive(payload)
	}
	return b.err
}

func (b *memoryBus) Subscribe(_ context.Context, _ string, subscribed func(), receive func([]byte)) {
	b.subscribed, b.receive = subscribed, receive
}

func TestRelay(t *testing.T) {
	ctx := context.Background()

	Convey("Given a running relay with two connections of a user", t, func() {
		hub, bus := NewHub(), &memoryBus{}
		relay := NewRelay(hub, bus, testutil.NewTestLogger())
		relay.Run(ctx)
		bus.subscribed()
		first, second := queued(), queued()
		first.id, second.id = "a", "b"
		hub.Register(first, "user-1", false)
		hub.Register(second, "user-1", false)

		Convey("It is ready after the first subscription", func() {
			select {
			case <-relay.Ready():
			default:
				So("not ready", ShouldBeEmpty)
			}
		})

		Convey("A published message comes back from the bus to all but the excluded one", func() {
			So(relay.Publish(ctx, "user-1", ServerMessage{Type: "read", Data: map[string]int{"count": 2}}, "a"), ShouldBeNil)

			So(len(first.queue), ShouldEqual, 0)
			got := <-second.queue
			So(got.Type, ShouldEqual, "read")
			data, ok := got.Data.(json.RawMessage)
			So(ok, ShouldBeTrue)
			So(string(data), ShouldEqual, `{"count":2}`)
		})

		Convey("A bus failure and unserializable data are reported", func() {
			So(relay.Publish(ctx, "user-1", ServerMessage{Data: make(chan int)}, ""), ShouldNotBeNil)
			bus.err = testutil.ErrRedisUnavailable
			So(relay.Publish(ctx, "user-1", ServerMessage{Type: "read"}, ""), ShouldWrap, testutil.ErrRedisUnavailable)
		})

		Convey("Garbage on the bus is skipped", func() {
			bus.receive([]byte("{"))
			So(len(second.queue), ShouldEqual, 0)
		})
	})
}
