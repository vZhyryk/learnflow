package worker

import (
	"context"
	"errors"
	"net"
	"slices"
	"testing"

	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	"github.com/redis/go-redis/v9"
	. "github.com/smartystreets/goconvey/convey"
)

// listHook keeps one Redis list in memory, head first, so no server is needed.
type listHook struct {
	items []string
	// shortReply makes BRPOP answer with the key alone.
	shortReply bool
}

func (h *listHook) DialHook(next redis.DialHook) redis.DialHook {
	return func(ctx context.Context, network, addr string) (net.Conn, error) { return next(ctx, network, addr) }
}

func (h *listHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}

func (h *listHook) ProcessHook(redis.ProcessHook) redis.ProcessHook {
	return func(_ context.Context, cmd redis.Cmder) error {
		switch c := cmd.(type) {
		case *redis.IntCmd:
			data, ok := c.Args()[2].([]byte)
			if !ok {
				return errors.New("value is not bytes")
			}
			value := string(data)
			if c.Name() == "lpush" {
				h.items = slices.Insert(h.items, 0, value)
			} else {
				h.items = append(h.items, value)
			}
		case *redis.StringSliceCmd:
			if h.shortReply {
				c.SetVal([]string{"queue"})
				return nil
			}
			if c.Name() != "brpop" || len(h.items) == 0 {
				return errors.New("unexpected " + c.Name())
			}
			last := len(h.items) - 1
			c.SetVal([]string{"queue", h.items[last]})
			h.items = h.items[:last]
		}
		return nil
	}
}

func TestQueueOrder(t *testing.T) {
	ctx := context.Background()

	Convey("Given two published events", t, func() {
		hook := &listHook{}
		client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
		client.AddHook(hook)
		publisher := events.NewRedisPublisher(client)
		So(publisher.Publish(ctx, "queue", "A"), ShouldBeNil)
		So(publisher.Publish(ctx, "queue", "B"), ShouldBeNil)
		w := newTestEmailWorker()
		w.redisClient = client
		next := func() (string, bool) {
			message, skip, _ := nextMessage(ctx, client, "queue", w.logger)
			return message, skip
		}

		Convey("The older one is taken first, and again after a requeue", func() {
			first, _ := next()
			So(w.requeue(ctx, []byte(first)), ShouldBeTrue)
			again, _ := next()
			second, _ := next()

			So([]string{first, again, second}, ShouldResemble, []string{`"A"`, `"A"`, `"B"`})
		})

		Convey("A message whose idempotency check failed goes back to be taken next", func() {
			first, _ := next()
			w.handleMessageError(ctx, first, testutil.ErrRedisUnavailable)
			again, _ := next()

			So(again, ShouldEqual, `"A"`)
		})

		Convey("A reply without a value is skipped", func() {
			hook.shortReply = true

			_, skip := next()

			So(skip, ShouldBeTrue)
		})

		Convey("A failed pop is skipped", func() {
			hook.items = nil

			_, skip := next()

			So(skip, ShouldBeTrue)
		})
	})
}
