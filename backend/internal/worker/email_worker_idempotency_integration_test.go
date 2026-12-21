//go:build integration

package worker

import (
	"context"
	"testing"

	"learnflow_backend/internal/shared/mailer"

	. "github.com/smartystreets/goconvey/convey"
)

func TestIdempotencyKeyLifetime_Integration(t *testing.T) {
	Convey("Given an EmailWorker backed by real Redis", t, func() {
		ctx := context.Background()
		w, key := newRealRedisEmailWorker(t, "test_key:ttl")
		sent := 0
		w.mailer = &mockMailer{send: func(string, any, mailer.CCUser, []string) error {
			sent++
			return nil
		}}

		Convey("A message that is only taken up is held for the short processing time, not for a day", func() {
			_, _, err := w.handleMessage(ctx, `{"value": "value"}`)
			So(err, ShouldBeNil)

			ttl, err := w.redisClient.TTL(ctx, key).Result()

			So(err, ShouldBeNil)
			So(ttl, ShouldBeGreaterThan, idempotencyProcessingTTL-idempotencyProcessingTTL/10)
			So(ttl, ShouldBeLessThanOrEqualTo, idempotencyProcessingTTL)
		})

		Convey("Once the email went out, the key is held for the full duplicate-protection window", func() {
			payload, gotKey, err := w.handleMessage(ctx, `{"value": "value"}`)
			So(err, ShouldBeNil)
			So(gotKey, ShouldEqual, key)

			w.processAndHandleFailure(ctx, payload, gotKey)

			ttl, err := w.redisClient.TTL(ctx, key).Result()
			So(err, ShouldBeNil)
			So(sent, ShouldEqual, 1)
			So(ttl, ShouldBeGreaterThan, idempotencyDoneTTL-idempotencyDoneTTL/10)
			So(ttl, ShouldBeLessThanOrEqualTo, idempotencyDoneTTL)
		})
	})
}
