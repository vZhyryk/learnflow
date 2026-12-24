//go:build integration

package worker

import (
	"context"
	"errors"
	"fmt"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/mailer"
	"learnflow_backend/internal/shared/testutil"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	. "github.com/smartystreets/goconvey/convey"
)

// newRealRedisEmailWorker returns an EmailWorker wired to the docker-compose Redis
// (localhost:6379) with a unique idempotency key for this test run, cleaned up after.
func newRealRedisEmailWorker(t *testing.T, keyPrefix string) (w *EmailWorker[testPayload], key string) {
	t.Helper()
	w = newTestEmailWorker()
	w.redisClient = redis.NewClient(&redis.Options{Addr: "localhost:6379"})
	w.cfg.Name = fmt.Sprintf("%s:%d", keyPrefix, time.Now().UnixNano())
	key = GenerateIdempotencyKey(w.cfg.Name, testPayload{Value: "value"})
	testutil.CleanupClose(t, w.redisClient) // registered first: cleanups run last-in first-out, so the Del below still has a live client
	t.Cleanup(func() {
		if err := w.redisClient.Del(context.Background(), key).Err(); err != nil {
			t.Logf("cleanup del: %v", err)
		}
	})

	return w, key
}

func TestHandleMessage_Integration(t *testing.T) {
	Convey("handleMessage", t, func() {
		Convey("Unreachable redis (broken SetNX)", func() {
			w := newTestEmailWorker()
			w.redisClient = testutil.UnreachableRedis()

			result, idempotencyKey, err := w.handleMessage(context.Background(), `{"value": "value"}`)
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "idempotency check")
			So(result, ShouldBeNil)
			So(idempotencyKey, ShouldBeEmpty)
		})

		Convey("Duplicate message (SetNX ok=false) returns errAlreadyProcessed", func() {
			w, _ := newRealRedisEmailWorker(t, "test_key:duplicate")

			_, _, firstErr := w.handleMessage(context.Background(), `{"value": "value"}`)
			So(firstErr, ShouldBeNil)

			result, idempotencyKey, err := w.handleMessage(context.Background(), `{"value": "value"}`)
			So(errors.Is(err, errAlreadyProcessed), ShouldBeTrue)
			So(result, ShouldBeNil)
			So(idempotencyKey, ShouldBeEmpty)
		})

		Convey("Success returns the payload and idempotency key", func() {
			w, key := newRealRedisEmailWorker(t, "test_key:success")

			result, idempotencyKey, err := w.handleMessage(context.Background(), `{"value": "value"}`)
			So(err, ShouldBeNil)
			So(result, ShouldResemble, &testPayload{Value: "value"})
			So(idempotencyKey, ShouldEqual, key)
		})

		Convey("Unknown JSON fields on a struct payload are silently ignored, not rejected", func() {
			// handleMessage decodes with plain json.Unmarshal (helpers.ReadJSON rejects unknown fields), so a field from
			// a newer producer is dropped silently and the message is processed with the fields the struct declares.
			w := &EmailWorker[events.RegistrationAttemptPayload]{
				logger: testutil.NewTestLogger(),
				cfg: Config[events.RegistrationAttemptPayload]{
					EventType: "registration_attempt",
					Name:      fmt.Sprintf("registration_attempt:unknown-field:%d", time.Now().UnixNano()),
				},
			}
			w.redisClient = redis.NewClient(&redis.Options{Addr: "localhost:6379"})
			key := GenerateIdempotencyKey(w.cfg.Name, events.RegistrationAttemptPayload{UserID: "user-123"})
			testutil.CleanupClose(t, w.redisClient)
			t.Cleanup(func() {
				if err := w.redisClient.Del(context.Background(), key).Err(); err != nil {
					t.Logf("cleanup del: %v", err)
				}
			})

			message := `{"user_id": "user-123", "email": "user@example.com", "user_name": "John", "unexpected_new_field": "from a newer producer"}`
			result, idempotencyKey, err := w.handleMessage(context.Background(), message)

			So(err, ShouldBeNil)
			So(result, ShouldResemble, &events.RegistrationAttemptPayload{UserID: "user-123", Email: "user@example.com", UserName: "John"})
			So(idempotencyKey, ShouldEqual, key)
		})
	})
}

func TestProcessAndHandleFailureAfterShutdown_Integration(t *testing.T) {
	Convey("Given a worker whose context is cancelled while a send keeps failing", t, func() {
		w, key := newRealRedisEmailWorker(t, "test_key:shutdown")
		w.cfg.Schema = "test.html"
		w.cfg.EventType = key + ":queue"
		w.mailer = &mockMailer{send: func(_ string, _ any, _ mailer.CCUser, _ []string) error { return errSendFailed }}

		bg := context.Background()
		queue := w.cfg.EventType
		Reset(func() { So(w.redisClient.Del(bg, queue).Err(), ShouldBeNil) })
		So(w.redisClient.Set(bg, key, 1, time.Minute).Err(), ShouldBeNil)

		ctx, cancel := context.WithCancel(bg)
		cancel()
		payload := testPayload{Value: "value"}

		w.processAndHandleFailure(ctx, &payload, key)

		Convey("The message goes back to its queue and its key is cleared, so the next start sends it", func() {
			queued, err := w.redisClient.LRange(bg, queue, 0, -1).Result()
			So(err, ShouldBeNil)
			So(queued, ShouldResemble, []string{`{"value":"value"}`})

			exists, err := w.redisClient.Exists(bg, key).Result()
			So(err, ShouldBeNil)
			So(exists, ShouldEqual, int64(0))
		})
	})
}
