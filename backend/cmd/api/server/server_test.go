package server_test

import (
	"context"
	"learnflow_backend/cmd/api/app"
	"learnflow_backend/cmd/api/router"
	"learnflow_backend/cmd/api/server"
	authdomain "learnflow_backend/internal/auth/domain"
	"learnflow_backend/internal/infrastructure/ws"
	"learnflow_backend/internal/shared/testutil"
	"net/http"
	"net/http/httptest"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
	. "github.com/smartystreets/goconvey/convey"
)

func newTestServer(t *testing.T) (*server.Server, *app.App) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	a := &app.App{
		Logger: testutil.NewTestLogger(),
		Ctx:    ctx,
		Cancel: cancel,
	}
	a.Config.Port = 0 // OS-assigned free port
	a.Config.Timeouts.IdleTimeout = time.Second
	a.Config.Timeouts.ReadTimeout = time.Second
	a.Config.Timeouts.WriteTimeout = time.Second
	a.Config.Timeouts.ReadHeaderTimeout = time.Second

	handler := testutil.OkHandler()
	routeHandler := &router.RouteHandler{Router: handler, App: a}

	return server.NewServer(routeHandler, a), a
}

func waitForServe(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case serveErr := <-done:
		return serveErr
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return within 5s of SIGTERM — possible shutdown hang/goroutine leak")
		return nil
	}
}

func sendSIGTERM(t *testing.T) {
	t.Helper()
	So(syscall.Kill(os.Getpid(), syscall.SIGTERM), ShouldBeNil)
}

func TestServeGracefulShutdownCancelsContext(t *testing.T) {
	Convey("Serve", t, func() {
		Convey("On SIGTERM, it cancels the app context and shuts down cleanly", func() {
			srv, a := newTestServer(t)

			done := make(chan error, 1)
			go func() {
				done <- srv.Serve()
			}()

			// Give ListenAndServe time to start listening before signaling shutdown.
			time.Sleep(100 * time.Millisecond)
			So(a.Ctx.Err(), ShouldBeNil)

			sendSIGTERM(t)

			So(waitForServe(t, done), ShouldBeNil)
			So(a.Ctx.Err(), ShouldNotBeNil)
		})
	})
}

// TestServeGracefulShutdownWaitsForBackgroundWork proves that Serve waits for
// in-flight background work tracked via App.Wg before returning on SIGTERM.
func TestServeGracefulShutdownWaitsForBackgroundWork(t *testing.T) {
	Convey("Serve", t, func() {
		Convey("On SIGTERM, it waits for in-flight background work (App.Wg) before returning", func() {
			srv, a := newTestServer(t)

			workDone := make(chan struct{})
			a.Wg.Add(1)
			go func() {
				defer a.Wg.Done()
				<-a.Ctx.Done()
				time.Sleep(50 * time.Millisecond) // simulate brief in-flight cleanup work
				close(workDone)
			}()

			done := make(chan error, 1)
			go func() {
				done <- srv.Serve()
			}()

			time.Sleep(100 * time.Millisecond)
			sendSIGTERM(t)

			So(waitForServe(t, done), ShouldBeNil)

			select {
			case <-workDone:
				// background work completed before Serve returned — happens-before via App.Wg.Wait()
			default:
				t.Fatal("Serve returned before in-flight background work (App.Wg) completed")
			}
		})
	})
}

// registerSocket puts one real connection into the hub and returns the client side.
func registerSocket(ctx context.Context, t *testing.T, hub *ws.Hub) *websocket.Conn {
	t.Helper()

	registered := make(chan struct{})
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		session, err := ws.Authenticate(ctx, conn, testutil.NewTestLogger(), r,
			func(context.Context, string) (authdomain.Identity, bool, error) {
				return authdomain.Identity{User: &authdomain.User{ID: "user-1"}}, false, nil
			})
		if err != nil {
			return
		}
		defer hub.Register(ws.NewClient(ctx, session), "user-1", false)()
		close(registered)
		_, err = session.Read(ctx)
		t.Log(err)
	}))
	t.Cleanup(backend.Close)

	client := testutil.DialSocket(ctx, t, backend.URL)
	if err := client.Write(ctx, websocket.MessageText, []byte(`{"type":"auth","token":"t"}`)); err != nil {
		t.Fatalf("auth: %v", err)
	}
	<-registered

	return client
}

func TestServeClosesSocketsOnShutdown(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	Convey("Given a serving API with an open socket", t, func() {
		srv, _ := newTestServer(t)
		srv.Router.Hub = ws.NewHub()
		client := registerSocket(ctx, t, srv.Router.Hub)

		done := make(chan error, 1)
		go func() { done <- srv.Serve() }()
		time.Sleep(200 * time.Millisecond)

		Convey("SIGTERM closes it as going away, and Serve waits for the close to finish", func() {
			sendSIGTERM(t)

			// The client is not reading yet, so the close handshake cannot complete.
			select {
			case err := <-done:
				t.Fatalf("Serve returned before the socket was closed: %v", err)
			case <-time.After(300 * time.Millisecond):
			}

			_, _, err := client.Read(ctx)
			So(websocket.CloseStatus(err), ShouldEqual, websocket.StatusGoingAway)
			So(waitForServe(t, done), ShouldBeNil)
		})
	})
}

// idleBus is a bus that only reports when the subscription starts and ends.
type idleBus struct{ started, stopped chan struct{} }

func (b idleBus) Publish(context.Context, string, []byte) error { return nil }

func (b idleBus) Subscribe(ctx context.Context, _ string, _ func(), _ func([]byte)) {
	close(b.started)
	<-ctx.Done()
	time.Sleep(50 * time.Millisecond)
	close(b.stopped)
}

func TestServeRunsTheRelay(t *testing.T) {
	Convey("Given a server with a relay", t, func() {
		srv, a := newTestServer(t)
		bus := idleBus{started: make(chan struct{}), stopped: make(chan struct{})}
		srv.Router.Relay = ws.NewRelay(ws.NewHub(), bus, a.Logger, nil)

		Convey("Serve subscribes it and waits for it to stop", func() {
			done := make(chan error, 1)
			go func() { done <- srv.Serve() }()

			select {
			case <-bus.started:
			case <-time.After(5 * time.Second):
				t.Fatal("the relay was not started")
			}
			time.Sleep(100 * time.Millisecond)
			sendSIGTERM(t)

			So(waitForServe(t, done), ShouldBeNil)
			select {
			case <-bus.stopped:
			default:
				t.Fatal("Serve returned before the relay stopped")
			}
		})
	})
}
