package ws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	authdomain "learnflow_backend/internal/auth/domain"
	"learnflow_backend/internal/infrastructure/logger"

	"github.com/coder/websocket"
)

// authTimeout is how long a new connection may take to send its auth message; a variable for tests.
var authTimeout = 5 * time.Second

// recheckInterval is how often the last token of a silent connection is verified again; a variable for tests.
var recheckInterval = 30 * time.Second

// A client sends "auth" once per token refresh; each one costs a blocklist lookup.
const (
	maxRepeatedAuth    = 5
	repeatedAuthWindow = time.Minute
)

// readLimit caps one client frame; a 4000-character body with escaping and a token fits.
const readLimit = 32 << 10

// A connection whose peer does not answer a ping within pongTimeout is dropped; variables for tests.
var (
	pingInterval = 30 * time.Second
	pongTimeout  = 10 * time.Second
)

// ErrClient marks a failure caused by the client; like a 4xx it is not worth logging.
var ErrClient = errors.New("ws: client error")

// VerifyFunc checks an access token; authdomain.ErrInvalidToken means the token itself is bad.
type VerifyFunc func(ctx context.Context, token string) (id authdomain.Identity, blocked bool, err error)

type sessionKey struct{}

// Session is an authenticated connection; User is fixed for its whole life.
type Session struct {
	Conn *websocket.Conn
	User *authdomain.User

	verify VerifyFunc
	lg     *logger.Logger
	r      *http.Request

	// Only the reading goroutine touches these two.
	authCount int
	authSince time.Time

	mu     sync.Mutex
	token  string
	reason string
}

// WithSession puts the session into ctx.
func WithSession(ctx context.Context, session *Session) context.Context {
	return context.WithValue(ctx, sessionKey{}, session)
}

// SessionFromContext returns the session put by WithSession, or nil.
func SessionFromContext(ctx context.Context) *Session {
	session, ok := ctx.Value(sessionKey{}).(*Session)
	if !ok {
		return nil
	}
	return session
}

// Authenticate verifies the first message and then rechecks the token until ctx is done, so the caller must cancel it.
// On failure the connection is closed.
func Authenticate(ctx context.Context, conn *websocket.Conn, lg *logger.Logger, r *http.Request, verify VerifyFunc) (*Session, error) {
	s := &Session{Conn: conn, verify: verify, lg: lg, r: r}
	conn.SetReadLimit(readLimit)

	msg, err := s.readAuth(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.check(ctx, msg.Token); err != nil {
		return nil, fmt.Errorf("ws.Authenticate: %w", err)
	}

	go s.watch(ctx, recheckInterval)
	go s.keepAlive(ctx, pingInterval, pongTimeout)

	return s, nil
}

// Read returns the next command whose token passed the check; a repeated "auth" only replaces the token.
// Any error means the connection is closed.
func (s *Session) Read(ctx context.Context) (ClientMessage, error) {
	for {
		msg, err := s.read(ctx)
		if err != nil {
			return ClientMessage{}, err
		}
		if msg.Type == "auth" && !s.allowAuth(time.Now()) {
			s.close(websocket.StatusPolicyViolation, "too many auth messages")
			return ClientMessage{}, fmt.Errorf("%w: too many auth messages", ErrClient)
		}
		if err := s.check(ctx, msg.Token); err != nil {
			return ClientMessage{}, fmt.Errorf("ws.Read: %w", err)
		}
		if msg.Type != "auth" {
			return msg, nil
		}
	}
}

// allowAuth counts a repeated "auth" in a fixed window.
func (s *Session) allowAuth(now time.Time) bool {
	if now.Sub(s.authSince) >= repeatedAuthWindow {
		s.authSince, s.authCount = now, 0
	}
	s.authCount++

	return s.authCount <= maxRepeatedAuth
}

func (s *Session) readAuth(ctx context.Context) (ClientMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, authTimeout)
	defer cancel()

	msg, err := s.read(ctx)
	if err != nil {
		return msg, err
	}
	if msg.Type != "auth" {
		s.close(websocket.StatusPolicyViolation, "auth expected")
		return msg, fmt.Errorf("%w: expected auth, got %q", ErrClient, msg.Type)
	}

	return msg, nil
}

func (s *Session) read(ctx context.Context) (ClientMessage, error) {
	var msg ClientMessage
	_, data, err := s.Conn.Read(ctx)
	if err != nil {
		// The client left, sent nothing in time or we closed it; the library has dropped the connection.
		return msg, fmt.Errorf("%w: read: %w", ErrClient, err)
	}
	if err := json.Unmarshal(data, &msg); err != nil {
		s.close(websocket.StatusUnsupportedData, "invalid JSON")
		return msg, fmt.Errorf("%w: invalid JSON: %w", ErrClient, err)
	}

	return msg, nil
}

// check verifies a token sent by the client and remembers it; on failure it closes the connection.
func (s *Session) check(ctx context.Context, token string) error {
	code, reason, err := s.inspect(ctx, token)
	if err != nil {
		s.close(code, reason)
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = token

	return nil
}

// inspect verifies token; for a failure it also returns how to close the connection.
func (s *Session) inspect(ctx context.Context, token string) (websocket.StatusCode, string, error) {
	id, blocked, err := s.verify(ctx, token)
	switch {
	case errors.Is(err, authdomain.ErrTokenExpired):
		// Apart from "unauthorized": the frontend refreshes the token instead of logging out.
		return websocket.StatusPolicyViolation, "token expired", fmt.Errorf("%w: %w", ErrClient, err)
	case errors.Is(err, authdomain.ErrInvalidToken):
		return websocket.StatusPolicyViolation, "unauthorized", fmt.Errorf("%w: %w", ErrClient, err)
	case err != nil:
		// Not "unauthorized": the frontend would log everyone out while Redis is down.
		return websocket.StatusTryAgainLater, "try again later", fmt.Errorf("verify token: %w", err)
	case blocked || !s.sameUser(id.User):
		return websocket.StatusPolicyViolation, "unauthorized",
			fmt.Errorf("%w: token is blocked or belongs to another user or role", ErrClient)
	}

	return 0, "", nil
}

func (s *Session) lastToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.token
}

// sameUser fixes the user on the first call and compares with it afterwards.
func (s *Session) sameUser(user *authdomain.User) bool {
	if s.User == nil {
		s.User = user
		return true
	}
	return s.User.ID == user.ID && s.User.Role == user.Role
}

// keepAlive pings the peer; the pong is only processed while the handler is in Read.
func (s *Session) keepAlive(ctx context.Context, interval, timeout time.Duration) {
	defer s.recoverPanic("ws.keepAlive")

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		pingCtx, cancel := context.WithTimeout(ctx, timeout)
		err := s.Conn.Ping(pingCtx)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				// Any other ping failure means the peer is already gone.
				if errors.Is(err, context.DeadlineExceeded) {
					s.setReason(ReasonPingTimeout)
				}
				CloseNow(s.Conn, s.lg, s.r)
			}
			return
		}
	}
}

// recoverPanic closes only this connection; a panic in a bare goroutine would stop the whole server.
func (s *Session) recoverPanic(op string) {
	if rec := recover(); rec != nil {
		s.logError(fmt.Errorf("%s: panic: %v", op, rec))
		s.close(websocket.StatusInternalError, "internal error")
	}
}

// watch closes a silent connection whose token has expired or been revoked.
func (s *Session) watch(ctx context.Context, interval time.Duration) {
	defer s.recoverPanic("ws.watch")

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		token := s.lastToken()
		code, reason, err := s.inspect(ctx, token)
		// A failure of a token the client has replaced meanwhile says nothing about the new one.
		if err == nil || s.lastToken() != token {
			continue
		}
		s.close(code, reason)
		if ctx.Err() == nil && !errors.Is(err, ErrClient) {
			s.logError(fmt.Errorf("ws.watch: %w", err))
		}
		return
	}
}

func (s *Session) close(code websocket.StatusCode, reason string) {
	s.setReason(reasonOf(code, reason))
	Close(s.Conn, s.lg, s.r, code, reason)
}

func (s *Session) logError(err error) {
	logError(s.lg, s.r, err)
}
