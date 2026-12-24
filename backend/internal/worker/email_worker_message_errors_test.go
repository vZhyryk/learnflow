package worker

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"time"

	"github.com/redis/go-redis/v9"

	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

// newDLQCaptureWorker returns a worker whose DLQ writes are recorded instead of stored.
func newDLQCaptureWorker() (*EmailWorker[testPayload], *[]execCall) {
	var execs []execCall
	runner := &testutil.MockQueryRunner{
		ExecFn: func(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
			execs = append(execs, execCall{sql: sql, args: args})
			return pgconn.CommandTag{}, nil
		},
	}
	w := newTestEmailWorker()
	w.dlq = NewDLQ(runner, w.logger)
	w.cfg.AggregationType = "test"

	return w, &execs
}

func TestHandleMessageMarksInvalidPayloads(t *testing.T) {
	Convey("Given an EmailWorker whose idempotency check is not reached", t, func() {
		w := newTestEmailWorker()

		Convey("JSON that cannot be decoded is an invalid payload", func() {
			_, _, err := w.handleMessage(context.Background(), `{bad json`)

			So(errors.Is(err, errInvalidPayload), ShouldBeTrue)
			So(err.Error(), ShouldContainSubstring, "unmarshal")
		})

		Convey("A payload with missing required fields is an invalid payload and keeps its message", func() {
			_, _, err := w.handleMessage(context.Background(), `{}`)

			So(errors.Is(err, errInvalidPayload), ShouldBeTrue)
			So(err.Error(), ShouldContainSubstring, "missing fields")
		})
	})
}

func TestHandleMessageError(t *testing.T) {
	Convey("Given an EmailWorker that records its DLQ writes", t, func() {
		w, execs := newDLQCaptureWorker()
		const secret = "super-secret-token"

		Convey("A duplicate is skipped silently, nothing is written", func() {
			w.handleMessageError(context.Background(), `{"value":"v"}`, errAlreadyProcessed)

			So(*execs, ShouldBeEmpty)
		})

		Convey("An invalid payload goes to the DLQ as terminal, without its content", func() {
			raw := `{"raw_token":"` + secret + `",broken`
			w.handleMessageError(context.Background(), raw, invalidPayloadError{errors.New("test.event: unmarshal: bad")})

			So(*execs, ShouldHaveLength, 1)
			call := (*execs)[0]
			So(call.sql, ShouldContainSubstring, "failed_jobs")
			So(call.args[0], ShouldEqual, "test.event")
			So(call.args[1], ShouldEqual, "test")
			stored, ok := call.args[2].(string)
			So(ok, ShouldBeTrue)
			So(stored, ShouldContainSubstring, `"invalid_payload":true`)
			So(stored, ShouldContainSubstring, `"sha256"`)
			So(strings.Contains(stored, secret), ShouldBeFalse)
			So(call.args[3], ShouldContainSubstring, "unmarshal")
			So(call.args[4], ShouldEqual, dlqMaxAttempts)
		})

		Convey("An idempotency check failure with Redis unable to take the message back goes to the DLQ with zero attempts", func() {
			w.redisClient = redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1})
			raw := `{"value":"v"}`
			w.handleMessageError(context.Background(), raw, errors.New("test.event: idempotency check: redis down"))

			So(*execs, ShouldHaveLength, 1)
			call := (*execs)[0]
			So(call.args[2], ShouldEqual, raw)
			So(call.args[3], ShouldContainSubstring, "idempotency check")
			So(call.args[4], ShouldEqual, 0)
		})
	})
}

func TestInvalidPayloadSummary(t *testing.T) {
	Convey("invalidPayloadSummary", t, func() {
		Convey("Describes a message by size and hash and never contains it", func() {
			summary := invalidPayloadSummary("abc")

			So(summary["invalid_payload"], ShouldEqual, true)
			So(summary["bytes"], ShouldEqual, 3)
			So(summary["sha256"], ShouldEqual, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
		})

		Convey("Gives the same hash for the same message and a different one otherwise", func() {
			So(invalidPayloadSummary("a")["sha256"], ShouldEqual, invalidPayloadSummary("a")["sha256"])
			So(invalidPayloadSummary("a")["sha256"], ShouldNotEqual, invalidPayloadSummary("b")["sha256"])
		})
	})
}

func TestFailedTokenEmailsAreStoredRedacted(t *testing.T) {
	Convey("Given a worker for one-time-token emails that records its DLQ writes", t, func() {
		var execs []execCall
		runner := &testutil.MockQueryRunner{
			ExecFn: func(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
				execs = append(execs, execCall{sql: sql, args: args})
				return pgconn.CommandTag{}, nil
			},
		}
		w := &EmailWorker[events.TokenPayload]{
			logger:      testutil.NewTestLogger(),
			dlq:         NewDLQ(runner, testutil.NewTestLogger()),
			redisClient: testutil.UnreachableRedis(),
			cfg:         Config[events.TokenPayload]{EventType: "user.token", AggregationType: "user"},
		}
		const secret = "super-secret-token"
		payload := events.TokenPayload{UserID: "user-1", Email: "u@example.com", RawToken: secret, UserName: "John", ExpiresAt: time.Now().Add(time.Hour)}

		Convey("When sending fails for good, the row holds no token and is terminal", func() {
			w.moveToDLQ(context.Background(), &payload, "key", errors.New("smtp down"))

			So(execs, ShouldHaveLength, 1)
			So(execs[0].args[2], ShouldNotContainSubstring, secret)
			So(execs[0].args[2], ShouldContainSubstring, "token_sha256")
			So(execs[0].args[4], ShouldEqual, dlqMaxAttempts)
		})

		Convey("When the idempotency check fails, the raw message with the token is not stored either", func() {
			raw, err := json.Marshal(payload)
			So(err, ShouldBeNil)

			w.handleMessageError(context.Background(), string(raw), errors.New("idempotency check failed"))

			So(execs, ShouldHaveLength, 1)
			So(execs[0].args[2], ShouldNotContainSubstring, secret)
			So(execs[0].args[4], ShouldEqual, dlqMaxAttempts)
		})
	})
}
