//go:build integration

package worker

import (
	"context"
	"testing"

	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

func TestQueueOrder_Integration(t *testing.T) {
	ctx := context.Background()
	const queue = "test.queue_order"

	Convey("Given three events published in order", t, func() {
		client := testutil.NewTestRedisClient(t)
		So(client.Del(ctx, queue).Err(), ShouldBeNil)
		publisher := events.NewRedisPublisher(client)
		for _, v := range []string{"A", "B", "C"} {
			So(publisher.Publish(ctx, queue, v), ShouldBeNil)
		}
		next := func() string {
			message, _, _ := nextMessage(ctx, client, queue, testutil.NewTestLogger())
			return message
		}

		Convey("They are taken in the order of publishing", func() {
			So([]string{next(), next(), next()}, ShouldResemble, []string{`"A"`, `"B"`, `"C"`})
		})

		Convey("A requeued message is taken again before the others", func() {
			w := &EmailWorker[events.TokenPayload]{redisClient: client, cfg: Config[events.TokenPayload]{EventType: queue}}
			first := next()

			So(w.requeue(ctx, []byte(first)), ShouldBeTrue)

			So([]string{next(), next(), next()}, ShouldResemble, []string{`"A"`, `"B"`, `"C"`})
		})
	})
}
