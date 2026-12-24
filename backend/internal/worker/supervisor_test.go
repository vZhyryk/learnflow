package worker

import (
	"bytes"
	"context"
	"fmt"
	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/infrastructure/sanitizer"
	"learnflow_backend/internal/shared/testutil"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"
)

// panicNTimesWorker panics on its first n Run calls, then blocks until ctx is done like a real worker loop;
// every call is reported on calledCh so tests can wait for it without polling.
type panicNTimesWorker struct {
	n        int32
	calls    atomic.Int32
	calledCh chan int32
}

func (w *panicNTimesWorker) Run(ctx context.Context) {
	c := w.calls.Add(1)
	select {
	case w.calledCh <- c:
	default:
	}
	if c <= w.n {
		panic(fmt.Sprintf("induced panic #%d", c))
	}
	<-ctx.Done()
}

// ctxAwareWorker returns from Run as soon as ctx is done, simulating a blocking
// call (e.g. BLPop) that woke up because of shutdown rather than an error.
type ctxAwareWorker struct {
	calls atomic.Int32
}

func (w *ctxAwareWorker) Run(ctx context.Context) {
	w.calls.Add(1)
	<-ctx.Done()
}

// signalingWriter is an io.Writer that notifies sig after every Write, so a test can wait for a log line
// on a channel instead of polling the buffer.
type signalingWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
	sig chan struct{}
}

func newSignalingWriter() *signalingWriter {
	return &signalingWriter{sig: make(chan struct{}, 1)}
}

func (w *signalingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	n, err := w.buf.Write(p)
	w.mu.Unlock()

	select {
	case w.sig <- struct{}{}:
	default:
	}
	return n, err
}

func (w *signalingWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// waitForLogSubstring blocks until sw's buffer contains substr or the deadline
// elapses, failing the test in the latter case.
func waitForLogSubstring(t *testing.T, sw *signalingWriter, substr string, timeout time.Duration) {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case <-sw.sig:
			if strings.Contains(sw.String(), substr) {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for log to contain %q", substr)
		}
	}
}

func TestRunSupervisedPlainRestartsAfterPanic(t *testing.T) {
	Convey("Given a worker that panics twice before blocking on ctx.Done", t, func() {
		const n = 2
		w := &panicNTimesWorker{n: n, calledCh: make(chan int32, n+1)}
		log := testutil.NewTestLogger()
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)

		done := make(chan struct{})
		go func() {
			RunSupervised(ctx, log, Supervision{}, w)
			close(done)
		}()

		Convey("Run is invoked n+1 times, surviving each panic via restart", func() {
			for i := int32(1); i <= n+1; i++ {
				select {
				case call := <-w.calledCh:
					So(call, ShouldEqual, i)
				case <-time.After(5 * time.Second):
					t.Fatalf("timed out waiting for call #%d", i)
				}
			}
			So(w.calls.Load(), ShouldEqual, n+1)

			cancel()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("RunSupervised did not return after ctx cancellation")
			}
		})
	})
}

func TestRunSupervisedPlainShutdownDoesNotTriggerExtraRestart(t *testing.T) {
	Convey("Given ctx already cancelled before RunSupervised starts", t, func() {
		w := &ctxAwareWorker{}
		log := testutil.NewTestLogger()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		start := time.Now()
		RunSupervised(ctx, log, Supervision{}, w)
		elapsed := time.Since(start)

		Convey("Run is called exactly once and no restartBackoff delay is paid", func() {
			So(w.calls.Load(), ShouldEqual, int32(1))
			So(elapsed, ShouldBeLessThan, restartBackoff)
		})
	})
}

func TestRunSupervisedPlainLogsPanicWithStackTrace(t *testing.T) {
	Convey("Given a worker that panics exactly once", t, func() {
		log, buf := testutil.NewBufferLogger(logger.LevelInfo)
		w := &panicNTimesWorker{n: 1, calledCh: make(chan int32, 2)}
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)

		done := make(chan struct{})
		go func() {
			RunSupervised(ctx, log, Supervision{}, w)
			close(done)
		}()

		Convey("the recovered panic and its stack trace are logged", func() {
			<-w.calledCh // first call: panics
			<-w.calledCh // second call: blocks on ctx.Done, proving the restart happened
			cancel()

			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("RunSupervised did not return after ctx cancellation")
			}

			logged := buf.String()
			So(logged, ShouldContainSubstring, "worker panic:")
			So(logged, ShouldContainSubstring, "induced panic #1")
			So(logged, ShouldContainSubstring, "goroutine")
		})
	})
}

// TestRunSupervisedPlainProtectsOutboxPollerFromNilDBPanic wraps a real OutboxPoller with a nil db.QueryRunner,
// so its first poll panics: the supervisor shields the package's real workers, not just a stub.
func TestRunSupervisedPlainProtectsOutboxPollerFromNilDBPanic(t *testing.T) {
	Convey("Given an OutboxPoller wired with a nil db.QueryRunner", t, func() {
		sw := newSignalingWriter()
		log := logger.New(sw, sanitizer.NewSanitizer("***", 2000, nil), logger.LevelInfo)
		poller := NewOutboxPoller(nil, &mockPublisher{}, log, testutil.NoopTransactor{})

		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)

		done := make(chan struct{})
		go func() {
			RunSupervised(ctx, log, Supervision{}, poller)
			close(done)
		}()

		Convey("the nil-pointer panic inside Run is recovered and logged, not crashing the process", func() {
			waitForLogSubstring(t, sw, "worker panic:", 15*time.Second)

			cancel()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("RunSupervised did not return after ctx cancellation")
			}
		})
	})
}

type recordingPanicAlerter struct {
	names chan string
}

func (a *recordingPanicAlerter) WorkerPanicked(_ context.Context, workerName string) {
	a.names <- workerName
}

func TestRunSupervisedReportsPanic(t *testing.T) {
	Convey("Given a worker that panics once and an alerter", t, func() {
		w := &panicNTimesWorker{n: 1, calledCh: make(chan int32, 3)}
		alerter := &recordingPanicAlerter{names: make(chan string, 3)}
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)

		done := make(chan struct{})
		go func() {
			RunSupervised(ctx, testutil.NewTestLogger(), Supervision{Alerter: alerter}, w)
			close(done)
		}()

		Convey("The alerter hears about the panic with the worker's type name, without the module path", func() {
			select {
			case name := <-alerter.names:
				So(name, ShouldEqual, "*worker.panicNTimesWorker")
			case <-time.After(5 * time.Second):
				t.Fatal("the panic was not reported")
			}

			cancel()
			<-done
		})
	})
}

func TestRunSupervisedDoesNotReportAPanicDuringShutdown(t *testing.T) {
	Convey("Given a worker that panics after the context was cancelled", t, func() {
		w := &panicNTimesWorker{n: 1, calledCh: make(chan int32, 2)}
		alerter := &recordingPanicAlerter{names: make(chan string, 1)}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		RunSupervised(ctx, testutil.NewTestLogger(), Supervision{Alerter: alerter}, w)

		Convey("No alert is sent although the worker did run", func() {
			So(w.calls.Load(), ShouldEqual, 1)
			So(alerter.names, ShouldBeEmpty)
		})
	})
}

type panickingAlerter struct{}

func (panickingAlerter) WorkerPanicked(_ context.Context, _ string) { panic("alerter broke") }

func TestRunSupervisedSurvivesAPanickingAlerter(t *testing.T) {
	Convey("Given a worker that panics once and an alerter that panics too", t, func() {
		w := &panicNTimesWorker{n: 1, calledCh: make(chan int32, 3)}
		log, buf := testutil.NewBufferLogger(logger.LevelInfo)
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)

		done := make(chan struct{})
		go func() {
			RunSupervised(ctx, log, Supervision{Alerter: panickingAlerter{}}, w)
			close(done)
		}()

		Convey("The worker is restarted and both panics are logged", func() {
			for want := int32(1); want <= 2; want++ {
				select {
				case got := <-w.calledCh:
					So(got, ShouldEqual, want)
				case <-time.After(5 * time.Second):
					t.Fatal("the worker was not restarted")
				}
			}

			cancel()
			<-done
			So(strings.Count(buf.String(), "worker panic"), ShouldEqual, 2)
		})
	})
}
