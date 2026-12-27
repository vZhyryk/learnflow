package worker

import (
	"context"
	"fmt"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	. "github.com/smartystreets/goconvey/convey"
)

func newTestEmailWorker() *EmailWorker[testPayload] {
	return &EmailWorker[testPayload]{
		logger: testutil.NewTestLogger(),
		cfg: Config[testPayload]{
			EventType: "test.event",
			Name:      "test_event",
		},
	}
}

func TestHandleRunBRPopErrorsRedisNil(t *testing.T) {
	Convey("Given an EmailWorker", t, func() {
		Convey("When BRPop returns redis.Nil (no message available)", func() {
			w := newTestEmailWorker()

			shouldContinue, shouldReturn := handleRunBRPopErrors(redis.Nil, w.cfg.EventType, w.logger)

			So(shouldContinue, ShouldBeTrue)
			So(shouldReturn, ShouldBeFalse)
		})
	})
}

func TestHandleRunBRPopErrorsContextCanceled(t *testing.T) {
	Convey("Given an EmailWorker", t, func() {
		Convey("When BRPop fails because the context was canceled", func() {
			w := newTestEmailWorker()

			shouldContinue, shouldReturn := handleRunBRPopErrors(context.Canceled, w.cfg.EventType, w.logger)

			So(shouldContinue, ShouldBeFalse)
			So(shouldReturn, ShouldBeTrue)
		})

		Convey("When BRPop fails because the context deadline was exceeded", func() {
			w := newTestEmailWorker()

			shouldContinue, shouldReturn := handleRunBRPopErrors(context.DeadlineExceeded, w.cfg.EventType, w.logger)

			So(shouldContinue, ShouldBeFalse)
			So(shouldReturn, ShouldBeTrue)
		})

		Convey("When BRPop fails with a context error wrapped by another error", func() {
			w := newTestEmailWorker()

			shouldContinue, shouldReturn := handleRunBRPopErrors(fmt.Errorf("brpop: %w", context.Canceled), w.cfg.EventType, w.logger)

			So(shouldContinue, ShouldBeFalse)
			So(shouldReturn, ShouldBeTrue)
		})
	})
}

func TestHandleRunBRPopErrorsUnexpectedError(t *testing.T) {
	Convey("Given an EmailWorker", t, func() {
		Convey("When BRPop fails with an unexpected, non-context error", func() {
			w := newTestEmailWorker()

			shouldContinue, shouldReturn := handleRunBRPopErrors(testutil.ErrRedisUnavailable, w.cfg.EventType, w.logger)

			So(shouldContinue, ShouldBeTrue)
			So(shouldReturn, ShouldBeFalse)
		})
	})
}

func TestHandleRunBRPopErrorsNoError(t *testing.T) {
	Convey("Given an EmailWorker", t, func() {
		Convey("When BRPop succeeds", func() {
			w := newTestEmailWorker()

			shouldContinue, shouldReturn := handleRunBRPopErrors(nil, w.cfg.EventType, w.logger)

			So(shouldContinue, ShouldBeFalse)
			So(shouldReturn, ShouldBeFalse)
		})
	})
}

func TestHandleMessage(t *testing.T) {
	Convey("handleMessage", t, func() {
		Convey("Invalid JSON", func() {
			w := newTestEmailWorker()

			result, idempotencyKey, err := w.handleMessage(context.Background(), "")
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "unmarshal")
			So(result, ShouldBeNil)
			So(idempotencyKey, ShouldBeEmpty)
		})

		Convey("Break validate", func() {
			w := newTestEmailWorker()

			result, idempotencyKey, err := w.handleMessage(context.Background(), `{"value": ""}`)
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldStartWith, "test_event: invalid payload")
			So(err.Error(), ShouldContainSubstring, "Value")
			So(result, ShouldBeNil)
			So(idempotencyKey, ShouldBeEmpty)
		})

		Convey("JSON null payload (e.g. a nil interface published upstream)", func() {
			w := &EmailWorker[events.RegistrationAttemptPayload]{
				logger: testutil.NewTestLogger(),
				cfg: Config[events.RegistrationAttemptPayload]{
					EventType: "registration_attempt",
					Name:      "registration_attempt",
				},
			}

			result, idempotencyKey, err := w.handleMessage(context.Background(), "null")

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "missing fields")
			So(result, ShouldBeNil)
			So(idempotencyKey, ShouldBeEmpty)
		})

		Convey("An unreachable Redis fails the idempotency check and keeps the message to requeue", func() {
			w := newTestEmailWorker()
			w.redisClient = testutil.UnreachableRedis()
			defer func() { So(w.redisClient.Close(), ShouldBeNil) }()

			result, _, err := w.handleMessage(context.Background(), `{"value": "value"}`)

			So(err, ShouldNotBeNil)
			So(result, ShouldBeNil)
		})
	})
}

func TestWaitAfterBRPopError(t *testing.T) {
	Convey("Given a backoff after a failed BRPop", t, func() {
		Convey("It waits for the whole pause while the context is alive", func() {
			start := time.Now()
			waitAfterBRPopError(context.Background(), 30*time.Millisecond)

			So(time.Since(start), ShouldBeGreaterThanOrEqualTo, 30*time.Millisecond)
		})

		Convey("It returns at once when the context is already done", func() {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()

			start := time.Now()
			waitAfterBRPopError(ctx, time.Minute)

			So(time.Since(start), ShouldBeLessThan, time.Second)
		})
	})
}
