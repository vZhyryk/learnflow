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
	"strings"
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

	client, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(backend.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	if resp.Body != nil {
		if err := resp.Body.Close(); err != nil {
			t.Log(err)
		}
	}
	t.Cleanup(func() { client.CloseNow() }) //nolint:errcheck,gosec // test cleanup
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

		Convey("SIGTERM closes it as going away and Serve returns", func() {
			status := make(chan websocket.StatusCode, 1)
			go func() {
				_, _, err := client.Read(ctx)
				status <- websocket.CloseStatus(err)
			}()
			sendSIGTERM(t)

			So(waitForServe(t, done), ShouldBeNil)
			So(<-status, ShouldEqual, websocket.StatusGoingAway)
		})
	})
}
