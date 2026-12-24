package worker

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

type scheduledTest string

// runScheduled starts Run in a goroutine and returns a func that cancels it and waits for it to return.
func runScheduled[T any](w *ScheduledWorker[T]) (stop func() bool) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		w.Run(ctx)
		close(done)
	}()

	return func() bool {
		cancel()
		select {
		case <-done:
			return true
		case <-time.After(time.Second):
			return false
		}
	}
}

func TestScheduledWorkerRun(t *testing.T) {
	Convey("Given a ScheduledWorker", t, func() {
		var calls atomic.Int32
		var fnErr error
		fn := func(context.Context) error {
			calls.Add(1)
			return fnErr
		}

		Convey("It runs once right away, without waiting for the first tick", func() {
			stop := runScheduled(NewScheduledWorker[scheduledTest](testutil.NewTestLogger(), time.Hour, "test", fn))

			So(waitFor(func() bool { return calls.Load() >= 1 }), ShouldBeTrue)
			So(stop(), ShouldBeTrue)
			So(calls.Load(), ShouldEqual, 1)
		})

		Convey("It runs again on every interval", func() {
			stop := runScheduled(NewScheduledWorker[scheduledTest](testutil.NewTestLogger(), 5*time.Millisecond, "test", fn))

			So(waitFor(func() bool { return calls.Load() >= 3 }), ShouldBeTrue)
			So(stop(), ShouldBeTrue)
		})

		Convey("A failing run is only logged and the next run still happens", func() {
			fnErr = testutil.ErrDBUnexpected
			stop := runScheduled(NewScheduledWorker[scheduledTest](testutil.NewTestLogger(), 5*time.Millisecond, "test", fn))

			So(waitFor(func() bool { return calls.Load() >= 2 }), ShouldBeTrue)
			So(stop(), ShouldBeTrue)
		})

		Convey("It passes its context to fn and returns once the context is cancelled", func() {
			var gotCtx atomic.Bool
			withCtx := func(ctx context.Context) error {
				gotCtx.Store(ctx != nil)
				return nil
			}
			stop := runScheduled(NewScheduledWorker[scheduledTest](testutil.NewTestLogger(), time.Hour, "test", withCtx))

			So(waitFor(gotCtx.Load), ShouldBeTrue)
			So(stop(), ShouldBeTrue)
		})
	})
}

type fakeSlotGenerator struct {
	calls atomic.Int32
}

func (g *fakeSlotGenerator) GenerateSlots(context.Context) error {
	g.calls.Add(1)
	return nil
}

func TestNewGenerateSlotsWorker(t *testing.T) {
	Convey("Given a slot generation worker", t, func() {
		generator := &fakeSlotGenerator{}
		stop := runScheduled(NewGenerateSlotsWorker(testutil.NewTestLogger(), time.Hour, generator))

		Convey("It tops up the slots as soon as it starts", func() {
			So(waitFor(func() bool { return generator.calls.Load() >= 1 }), ShouldBeTrue)
			So(stop(), ShouldBeTrue)
		})
	})
}

// waitFor polls cond for up to a second.
func waitFor(cond func() bool) bool {
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(time.Millisecond)
	}
	return false
}
