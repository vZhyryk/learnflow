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

func TestHandleRunBLPopErrorsRedisNil(t *testing.T) {
	Convey("Given an EmailWorker", t, func() {
		Convey("When BLPop returns redis.Nil (no message available)", func() {
			w := newTestEmailWorker()

			shouldContinue, shouldReturn := handleRunBLPopErrors(redis.Nil, w.cfg.EventType, w.logger)

			So(shouldContinue, ShouldBeTrue)
			So(shouldReturn, ShouldBeFalse)
		})
	})
}

func TestHandleRunBLPopErrorsContextCanceled(t *testing.T) {
	Convey("Given an EmailWorker", t, func() {
		Convey("When BLPop fails because the context was canceled", func() {
			w := newTestEmailWorker()

			shouldContinue, shouldReturn := handleRunBLPopErrors(context.Canceled, w.cfg.EventType, w.logger)

			So(shouldContinue, ShouldBeFalse)
			So(shouldReturn, ShouldBeTrue)
		})

		Convey("When BLPop fails because the context deadline was exceeded", func() {
			w := newTestEmailWorker()

			shouldContinue, shouldReturn := handleRunBLPopErrors(context.DeadlineExceeded, w.cfg.EventType, w.logger)

			So(shouldContinue, ShouldBeFalse)
			So(shouldReturn, ShouldBeTrue)
		})

		Convey("When BLPop fails with a context error wrapped by another error", func() {
			w := newTestEmailWorker()

			shouldContinue, shouldReturn := handleRunBLPopErrors(fmt.Errorf("blpop: %w", context.Canceled), w.cfg.EventType, w.logger)

			So(shouldContinue, ShouldBeFalse)
			So(shouldReturn, ShouldBeTrue)
		})
	})
}

func TestHandleRunBLPopErrorsUnexpectedError(t *testing.T) {
	Convey("Given an EmailWorker", t, func() {
		Convey("When BLPop fails with an unexpected, non-context error", func() {
			w := newTestEmailWorker()

			shouldContinue, shouldReturn := handleRunBLPopErrors(testutil.ErrRedisUnavailable, w.cfg.EventType, w.logger)

			So(shouldContinue, ShouldBeTrue)
			So(shouldReturn, ShouldBeFalse)
		})
	})
}

func TestHandleRunBLPopErrorsNoError(t *testing.T) {
	Convey("Given an EmailWorker", t, func() {
		Convey("When BLPop succeeds", func() {
			w := newTestEmailWorker()

			shouldContinue, shouldReturn := handleRunBLPopErrors(nil, w.cfg.EventType, w.logger)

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

func TestWaitAfterBLPopError(t *testing.T) {
	Convey("Given a backoff after a failed BLPop", t, func() {
		Convey("It waits for the whole pause while the context is alive", func() {
			start := time.Now()
			waitAfterBLPopError(context.Background(), 30*time.Millisecond)

			So(time.Since(start), ShouldBeGreaterThanOrEqualTo, 30*time.Millisecond)
		})

		Convey("It returns at once when the context is already done", func() {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()

			start := time.Now()
			waitAfterBLPopError(ctx, time.Minute)

			So(time.Since(start), ShouldBeLessThan, time.Second)
		})
	})
}
