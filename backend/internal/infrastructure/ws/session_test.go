package ws

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	authdomain "learnflow_backend/internal/auth/domain"
	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/shared/testutil"

	"github.com/coder/websocket"
	. "github.com/smartystreets/goconvey/convey"
)

type authResult struct {
	session *Session
	err     error
}

// shorten sets a timing variable for one test and returns how to restore it.
func shorten(v *time.Duration, d time.Duration) (restore func()) {
	previous := *v
	*v = d
	return func() { *v = previous }
}

// dialAuth runs Authenticate on a real connection, sends first and returns the outcome and the close status.
func dialAuth(t *testing.T, first string, wait time.Duration, verify VerifyFunc) (authResult, websocket.StatusCode) {
	t.Helper()

	done := make(chan authResult, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			done <- authResult{err: err}
			return
		}
		lg := testutil.NewTestLogger()
		defer CloseNow(conn, lg, r)

		ctx, cancel := context.WithTimeout(r.Context(), wait)
		defer cancel()
		session, err := Authenticate(ctx, conn, lg, r, verify)
		if err == nil {
			Close(conn, lg, r, websocket.StatusNormalClosure, "")
		}
		done <- authResult{session, err}
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := testutil.DialSocket(ctx, t, server.URL)

	if first != "" {
		if err := client.Write(ctx, websocket.MessageText, []byte(first)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	_, _, readErr := client.Read(ctx)

	return <-done, websocket.CloseStatus(readErr)
}

func verifyWith(blocked bool, err error) VerifyFunc {
	return func(context.Context, string) (authdomain.Identity, bool, error) {
		return authdomain.Identity{User: &authdomain.User{ID: "user-1"}}, blocked, err
	}
}

func TestAuthenticate(t *testing.T) {
	const auth = `{"type":"auth","token":"t"}`

	Convey("Given a new connection", t, func() {
		Convey("When the token is good, the session belongs to its user", func() {
			got, _ := dialAuth(t, auth, time.Second, verifyWith(false, nil))
			So(got.err, ShouldBeNil)
			So(got.session.User.ID, ShouldEqual, "user-1")
			So(SessionFromContext(WithSession(context.Background(), got.session)), ShouldEqual, got.session)
			So(SessionFromContext(context.Background()), ShouldBeNil)
		})

		for _, tc := range []struct {
			name    string
			first   string
			blocked bool
			err     error
			status  websocket.StatusCode
			client  bool
		}{
			{name: "the message is not JSON", first: "{", status: websocket.StatusUnsupportedData, client: true},
			{name: "the first type is wrong", first: `{"type":"support.message"}`, status: websocket.StatusPolicyViolation, client: true},
			{name: "the token is invalid", first: auth, err: authdomain.ErrInvalidToken, status: websocket.StatusPolicyViolation, client: true},
			{name: "the token has expired", first: auth, err: authdomain.ErrTokenExpired, status: websocket.StatusPolicyViolation, client: true},
			{name: "the token is blocked", first: auth, blocked: true, status: websocket.StatusPolicyViolation, client: true},
			{name: "the blocklist is offline", first: auth, err: testutil.ErrRedisUnavailable, status: websocket.StatusTryAgainLater},
		} {
			Convey("When "+tc.name, func() {
				got, status := dialAuth(t, tc.first, time.Second, verifyWith(tc.blocked, tc.err))
				So(got.session, ShouldBeNil)
				So(status, ShouldEqual, tc.status)
				So(errors.Is(got.err, ErrClient), ShouldEqual, tc.client)
			})
		}

		Convey("When the client stays silent, the auth timeout ends the wait", func() {
			defer shorten(&authTimeout, 50*time.Millisecond)()

			started := time.Now()
			got, _ := dialAuth(t, "", 3*time.Second, verifyWith(false, nil))
			So(errors.Is(got.err, context.DeadlineExceeded), ShouldBeTrue)
			So(errors.Is(got.err, ErrClient), ShouldBeTrue)
			So(time.Since(started), ShouldBeLessThan, time.Second)
		})
	})
}

const (
	authMsg  = `{"type":"auth","token":"good"}`
	sendMsg  = `{"type":"support.message","token":"good"}`
	otherMsg = `{"type":"support.message","token":"other"}`
)

// byToken treats "good" and "fresh" as user-1, "promoted" as user-1 with another role, "other" as another user and
// anything else as invalid.
func byToken(revoked *atomic.Bool) VerifyFunc {
	return func(_ context.Context, token string) (authdomain.Identity, bool, error) {
		users := map[string]authdomain.User{
			"good": {ID: "user-1"}, "fresh": {ID: "user-1"}, "other": {ID: "user-2"},
			"promoted": {ID: "user-1", Role: authdomain.RoleAdmin},
		}
		user, ok := users[token]
		if !ok {
			return authdomain.Identity{}, false, authdomain.ErrInvalidToken
		}
		return authdomain.Identity{User: &user}, revoked.Load(), nil
	}
}

// serveSession reads commands until the connection closes; "bye" closes it normally.
func serveSession(ctx context.Context, conn *websocket.Conn, lg *logger.Logger, r *http.Request, verify VerifyFunc) []string {
	var types []string
	session, err := Authenticate(ctx, conn, lg, r, verify)
	for err == nil {
		var msg ClientMessage
		if msg, err = session.Read(ctx); err == nil {
			types = append(types, msg.Type)
			if msg.Type == "bye" {
				Close(conn, lg, r, websocket.StatusNormalClosure, "")
				break
			}
		}
	}

	return types
}

// talk authenticates, sends the messages and returns what Session.Read delivered and how the server ended.
func talk(t *testing.T, verify VerifyFunc, afterAuth func(), messages ...string) ([]string, websocket.StatusCode) {
	t.Helper()

	delivered := make(chan []string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			delivered <- nil
			return
		}
		lg := testutil.NewTestLogger()
		defer CloseNow(conn, lg, r)

		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		types := serveSession(ctx, conn, lg, r, verify)
		delivered <- types
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := testutil.DialSocket(ctx, t, server.URL)

	for i, message := range messages {
		if err := client.Write(ctx, websocket.MessageText, []byte(message)); err != nil {
			t.Fatalf("write: %v", err)
		}
		if i == 0 && afterAuth != nil {
			afterAuth()
		}
	}
	_, _, readErr := client.Read(ctx)

	return <-delivered, websocket.CloseStatus(readErr)
}

func TestSessionRead(t *testing.T) {
	const bye = `{"type":"bye","token":"fresh"}`

	Convey("Given an authenticated connection", t, func() {
		revoked := &atomic.Bool{}

		Convey("When every token is good, commands arrive and a repeated auth does not", func() {
			got, status := talk(t, byToken(revoked), nil, authMsg, sendMsg, `{"type":"auth","token":"fresh"}`, bye)
			So(got, ShouldResemble, []string{"support.message", "bye"})
			So(status, ShouldEqual, websocket.StatusNormalClosure)
		})

		for _, tc := range []struct {
			name    string
			message string
			status  websocket.StatusCode
		}{
			{"a message has a bad token", `{"type":"support.message","token":"x"}`, websocket.StatusPolicyViolation},
			{"a message has another user's token", otherMsg, websocket.StatusPolicyViolation},
			{"the user's role has changed", `{"type":"support.message","token":"promoted"}`, websocket.StatusPolicyViolation},
			{"a message is not JSON", "{", websocket.StatusUnsupportedData},
		} {
			Convey("When "+tc.name+", it is not delivered", func() {
				got, status := talk(t, byToken(revoked), nil, authMsg, tc.message)
				So(got, ShouldBeEmpty)
				So(status, ShouldEqual, tc.status)
			})
		}

		Convey("When the token is revoked while the client is silent", func() {
			defer shorten(&recheckInterval, 10*time.Millisecond)()

			// Revoke only after the auth message has passed, so that the recheck is what closes.
			authed := make(chan struct{})
			var once sync.Once
			check := byToken(revoked)
			verify := func(ctx context.Context, token string) (authdomain.Identity, bool, error) {
				id, blocked, err := check(ctx, token)
				once.Do(func() { close(authed) })
				return id, blocked, err
			}

			_, status := talk(t, verify, func() { <-authed; revoked.Store(true) }, authMsg)
			So(status, ShouldEqual, websocket.StatusPolicyViolation)
		})
	})
}

// silent authenticates and waits for the recheck to end the connection.
func silent(t *testing.T, recheck func() (bool, error)) websocket.StatusCode {
	t.Helper()

	defer shorten(&recheckInterval, 10*time.Millisecond)()

	calls := &atomic.Int32{}
	_, status := talk(t, func(context.Context, string) (authdomain.Identity, bool, error) {
		id := authdomain.Identity{User: &authdomain.User{ID: "user-1"}}
		if calls.Add(1) == 1 {
			return id, false, nil
		}
		blocked, err := recheck()
		return id, blocked, err
	}, nil, authMsg)

	return status
}

func TestSessionRecheckFailures(t *testing.T) {
	Convey("Given a silent authenticated connection", t, func() {
		Convey("When the blocklist goes offline, the client is told to retry", func() {
			status := silent(t, func() (bool, error) { return false, testutil.ErrRedisUnavailable })
			So(status, ShouldEqual, websocket.StatusTryAgainLater)
		})

		Convey("When the check panics, only this connection is closed", func() {
			status := silent(t, func() (bool, error) { panic("boom") })
			So(status, ShouldEqual, websocket.StatusInternalError)
		})
	})
}

func TestCloseFailureIsNotFatal(t *testing.T) {
	Convey("Given a reason longer than a close frame allows", t, func() {
		// Closed only on a normal return: a panic in Close must not count.
		returned := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			lg := testutil.NewTestLogger()
			Close(conn, lg, r, websocket.StatusNormalClosure, strings.Repeat("x", 200))
			CloseNow(conn, lg, r)
			close(returned)
		}))
		defer server.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		client := testutil.DialSocket(ctx, t, server.URL)

		Convey("Closing only logs the failure and still returns", func() {
			_, _, err := client.Read(ctx)
			So(err, ShouldNotBeNil)
			So(arrives(returned), ShouldBeTrue)
		})
	})
}

func TestSessionKeepAliveAndReadLimit(t *testing.T) {
	Convey("Given an authenticated connection", t, func() {
		Convey("When the client stops answering pings, the server drops it", func() {
			defer shorten(&pingInterval, 10*time.Millisecond)()
			defer shorten(&pongTimeout, 20*time.Millisecond)()

			type outcome struct {
				err    error
				reason string
				expiry error
			}
			done := make(chan outcome, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					done <- outcome{err: err}
					return
				}
				lg := testutil.NewTestLogger()
				defer CloseNow(conn, lg, r)
				ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
				defer cancel()
				session, err := Authenticate(ctx, conn, lg, r, verifyWith(false, nil))
				if err == nil {
					_, err = session.Read(ctx)
					done <- outcome{err, session.CloseReason(), ctx.Err()}
					return
				}
				done <- outcome{err: err}
			}))
			defer server.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			client := testutil.DialSocket(ctx, t, server.URL)
			So(client.Write(ctx, websocket.MessageText, []byte(authMsg)), ShouldBeNil)

			// The client never reads, so it never sends a pong.
			got := <-done
			So(errors.Is(got.err, ErrClient), ShouldBeTrue)
			So(got.reason, ShouldEqual, ReasonPingTimeout)
			So(got.expiry, ShouldBeNil)
		})

		Convey("When the longest body arrives escaped, with a token, it fits the limit", func() {
			long := `{"type":"bye","token":"good","data":{"body":"` + strings.Repeat(`\u0001`, 4000) + `"},"pad":"` +
				strings.Repeat("x", 4096) + `"}`
			got, status := talk(t, byToken(&atomic.Bool{}), nil, authMsg, long)
			So(got, ShouldResemble, []string{"bye"})
			So(status, ShouldEqual, websocket.StatusNormalClosure)
		})

		Convey("When a frame is over the limit, the connection closes", func() {
			big := `{"type":"support.message","token":"good","data":"` + strings.Repeat("x", readLimit) + `"}`
			got, status := talk(t, byToken(&atomic.Bool{}), nil, authMsg, big)
			So(got, ShouldBeEmpty)
			So(status, ShouldEqual, websocket.StatusMessageTooBig)
		})
	})
}

// heldRecheck makes the first recheck of "good" wait and then fail, as if the token expired meanwhile. rechecked
// gets a signal for every check of "fresh" made after the release.
func heldRecheck() (verify VerifyFunc, checking, release, rechecked chan struct{}) {
	checking, release, rechecked = make(chan struct{}), make(chan struct{}), make(chan struct{}, 1)
	calls := &atomic.Int32{}
	verify = func(_ context.Context, token string) (authdomain.Identity, bool, error) {
		id := authdomain.Identity{User: &authdomain.User{ID: "user-1"}}
		if token != "good" || calls.Add(1) != 2 {
			select {
			case <-release:
				if token == "fresh" {
					select {
					case rechecked <- struct{}{}:
					default:
					}
				}
			default:
			}
			return id, false, nil
		}
		close(checking)
		<-release
		return authdomain.Identity{}, false, authdomain.ErrInvalidToken
	}

	return verify, checking, release, rechecked
}

// countCommands serves a session that reports every delivered command and returns the client side.
func countCommands(ctx context.Context, t *testing.T, verify VerifyFunc) (client *websocket.Conn, delivered <-chan struct{}) {
	t.Helper()

	commands := make(chan struct{}, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		lg := testutil.NewTestLogger()
		defer CloseNow(conn, lg, r)

		session, err := Authenticate(ctx, conn, lg, r, verify)
		for err == nil {
			if _, err = session.Read(ctx); err == nil {
				commands <- struct{}{}
			}
		}
	}))
	client = testutil.DialSocket(ctx, t, server.URL)
	t.Cleanup(func() {
		client.CloseNow() //nolint:errcheck,gosec // test cleanup
		server.Close()
	})

	return client, commands
}

func arrives(delivered <-chan struct{}) bool {
	select {
	case <-delivered:
		return true
	case <-time.After(time.Second):
		return false
	}
}

func TestSessionRecheckOfAReplacedToken(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	Convey("Given a recheck of the old token that is still running", t, func() {
		defer shorten(&recheckInterval, 10*time.Millisecond)()

		verify, checking, release, rechecked := heldRecheck()
		client, delivered := countCommands(ctx, t, verify)
		send := func(message string) {
			So(client.Write(ctx, websocket.MessageText, []byte(message)), ShouldBeNil)
		}
		send(authMsg)
		<-checking

		Convey("When the client has sent a new token, the old one failing changes nothing", func() {
			const command = `{"type":"bye","token":"fresh"}`
			send(`{"type":"auth","token":"fresh"}`)
			send(command)
			So(arrives(delivered), ShouldBeTrue)

			close(release)
			// The watcher is past the stale failure once it checks the new token again.
			So(arrives(rechecked), ShouldBeTrue)
			send(command)
			So(arrives(delivered), ShouldBeTrue)
		})
	})
}

func TestCloseReason(t *testing.T) {
	Convey("Given the ways a connection is ended", t, func() {
		for _, tc := range []struct {
			code websocket.StatusCode
			text string
			want string
		}{
			{websocket.StatusPolicyViolation, "unauthorized", ReasonUnauthorized},
			{websocket.StatusPolicyViolation, "token expired", ReasonTokenExpired},
			{websocket.StatusPolicyViolation, "too many auth messages", ReasonProtocol},
			{websocket.StatusPolicyViolation, "auth expected", ReasonProtocol},
			{websocket.StatusUnsupportedData, "invalid JSON", ReasonProtocol},
			{websocket.StatusTryAgainLater, "try again later", ReasonUnavailable},
			{websocket.StatusGoingAway, "server shutting down", ReasonShutdown},
			{websocket.StatusInternalError, "internal error", ReasonInternal},
		} {
			So(reasonOf(tc.code, tc.text), ShouldEqual, tc.want)
		}

		Convey("The first reason wins and without one the client left", func() {
			s := &Session{}
			So(s.CloseReason(), ShouldEqual, ReasonClient)
			s.setReason(ReasonSlow)
			s.setReason(ReasonProtocol)
			So(s.CloseReason(), ShouldEqual, ReasonSlow)
		})
	})
}

func TestRepeatedAuthLimit(t *testing.T) {
	const fresh = `{"type":"auth","token":"fresh"}`

	Convey("Given an authenticated connection", t, func() {
		var verified atomic.Int32
		good := verifyWith(false, nil)
		verify := func(ctx context.Context, token string) (authdomain.Identity, bool, error) {
			verified.Add(1)
			return good(ctx, token)
		}

		Convey("The sixth repeated auth in a window closes it without a lookup", func() {
			messages := make([]string, 0, maxRepeatedAuth+2)
			messages = append(messages, authMsg)
			for range maxRepeatedAuth + 1 {
				messages = append(messages, fresh)
			}
			_, status := talk(t, verify, nil, messages...)

			So(status, ShouldEqual, websocket.StatusPolicyViolation)
			So(verified.Load(), ShouldEqual, maxRepeatedAuth+1)
		})

		Convey("A new window starts the count again", func() {
			s, now := &Session{}, time.Now()
			for range maxRepeatedAuth {
				So(s.allowAuth(now), ShouldBeTrue)
			}
			So(s.allowAuth(now), ShouldBeFalse)
			So(s.allowAuth(now.Add(repeatedAuthWindow)), ShouldBeTrue)
		})
	})
}
