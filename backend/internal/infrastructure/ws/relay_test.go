package ws

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"learnflow_backend/internal/infrastructure/metrics"
	"learnflow_backend/internal/shared/testutil"

	"github.com/prometheus/client_golang/prometheus"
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
		relay := NewRelay(hub, bus, testutil.NewTestLogger(), nil)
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

// queueBus is a bus whose subscription runs until ctx is done, like the Redis one.
type queueBus struct{ payloads chan []byte }

func (b queueBus) Publish(ctx context.Context, _ string, payload []byte) error {
	select {
	case b.payloads <- payload:
	case <-ctx.Done():
	}
	return nil
}

func (b queueBus) Subscribe(ctx context.Context, _ string, _ func(), receive func([]byte)) {
	for {
		select {
		case <-ctx.Done():
			return
		case payload := <-b.payloads:
			receive(payload)
		}
	}
}

func TestRelayHeartbeat(t *testing.T) {
	Convey("Given a running relay with a staff connection", t, func() {
		defer shorten(&heartbeatInterval, 10*time.Millisecond)()

		hub, reg := NewHub(), prometheus.NewRegistry()
		staff := queued()
		hub.Register(staff, "admin-1", true)
		relay := NewRelay(hub, queueBus{payloads: make(chan []byte)}, testutil.NewTestLogger(), metrics.NewSocketMetrics(reg))

		Convey("Its heartbeats move the metric and reach no socket", func() {
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			relay.Run(ctx)

			last, ok := testutil.MetricValue(t, reg, "support_ws_relay_last_received_timestamp_seconds", nil)
			So(ok, ShouldBeTrue)
			So(last, ShouldBeGreaterThan, 0)
			So(len(staff.queue), ShouldEqual, 0)
		})
	})
}

func TestRelayPanic(t *testing.T) {
	Convey("Given a relay whose hub is broken", t, func() {
		relay := NewRelay(nil, &memoryBus{}, testutil.NewTestLogger(), nil)

		Convey("A panic in delivery or on resubscribe stays inside", func() {
			So(func() { relay.deliver([]byte(`{"type":"message"}`)) }, ShouldNotPanic)
			relay.subscribed()
			So(relay.subscribed, ShouldNotPanic)
		})
	})
}
