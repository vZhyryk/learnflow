package worker

import (
	"context"
	"errors"
	"learnflow_backend/internal/shared/testutil"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

func TestDLQWriterWrite(t *testing.T) {
	Convey("Given a DLQWriter", t, func() {
		Convey("When processErr is nil", func() {
			runner := &testutil.MockQueryRunner{
				ExecFn: func(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
					t.Fatal("Exec should not be called when processErr is nil")
					return pgconn.CommandTag{}, nil
				},
			}
			d := NewDLQ(runner, testutil.NewTestLogger())

			d.Write(context.Background(), "email.verify", "email_queue", map[string]string{"a": "b"}, nil, 3)
		})

		Convey("When the payload cannot be marshaled", func() {
			runner := &testutil.MockQueryRunner{
				ExecFn: func(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
					t.Fatal("Exec should not be called when marshal fails")
					return pgconn.CommandTag{}, nil
				},
			}
			d := NewDLQ(runner, testutil.NewTestLogger())

			d.Write(context.Background(), "email.verify", "email_queue", make(chan int), errors.New("process failed"), 3)
		})

		Convey("When the insert succeeds", func() {
			var gotArgs []any
			runner := &testutil.MockQueryRunner{
				ExecFn: func(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
					gotArgs = args
					return pgconn.CommandTag{}, nil
				},
			}
			d := NewDLQ(runner, testutil.NewTestLogger())

			d.Write(context.Background(), "email.verify", "email_queue", map[string]string{"a": "b"}, errors.New("process failed"), 3)

			So(gotArgs[0], ShouldEqual, "email.verify")
			So(gotArgs[1], ShouldEqual, "email_queue")
			So(gotArgs[2], ShouldEqual, `{"a":"b"}`)
			So(gotArgs[3], ShouldEqual, "process failed")
			So(gotArgs[4], ShouldEqual, 3)
		})
	})
}

func TestDLQWriterPersist(t *testing.T) {
	Convey("Given a DLQWriter", t, func() {
		persist := func(payload any, processErr error, execErr error) error {
			runner := &testutil.MockQueryRunner{
				ExecFn: func(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
					return pgconn.CommandTag{}, execErr
				},
			}

			return NewDLQ(runner, testutil.NewTestLogger()).Persist(context.Background(), "email.verify", "email_queue", payload, processErr, 3)
		}

		Convey("An empty process error is rejected", func() {
			err := persist(map[string]string{"a": "b"}, nil, nil)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "worker.DLQWriter.Persist")
		})

		Convey("A payload that cannot be marshaled is reported", func() {
			err := persist(make(chan int), errors.New("process failed"), nil)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "marshal")
		})

		Convey("A failing insert is reported, so the caller knows nothing was stored", func() {
			err := persist(map[string]string{"a": "b"}, errors.New("process failed"), testutil.ErrDBUnexpected)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "exec")
		})

		Convey("A stored event returns no error", func() {
			So(persist(map[string]string{"a": "b"}, errors.New("process failed"), nil), ShouldBeNil)
		})
	})
}
