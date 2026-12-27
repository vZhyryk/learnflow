package ws

import "github.com/coder/websocket"

// Why a connection ended, as returned by Session.CloseReason; a small fixed set, usable as a metric label.
const (
	ReasonClient       = "client"
	ReasonUnauthorized = "unauthorized"
	ReasonTokenExpired = "token_expired"
	ReasonProtocol     = "protocol"
	ReasonUnavailable  = "unavailable"
	ReasonSlow         = "slow"
	ReasonPingTimeout  = "ping_timeout"
	ReasonShutdown     = "shutdown"
	ReasonInternal     = "internal"
	// ReasonTooManyConnections is for a connection a handler refuses before using the session.
	ReasonTooManyConnections = "too_many_connections"
)

// CloseReason tells why the server ended the connection; ReasonClient when it did not.
func (s *Session) CloseReason() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.reason == "" {
		return ReasonClient
	}
	return s.reason
}

// setReason keeps the first reason: later closes are consequences of it.
func (s *Session) setReason(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.reason == "" {
		s.reason = reason
	}
}

func reasonOf(code websocket.StatusCode, text string) string {
	switch {
	case code == websocket.StatusPolicyViolation && text == "unauthorized":
		return ReasonUnauthorized
	case code == websocket.StatusPolicyViolation && text == "token expired":
		return ReasonTokenExpired
	case code == websocket.StatusTryAgainLater:
		return ReasonUnavailable
	case code == websocket.StatusGoingAway:
		return ReasonShutdown
	case code == websocket.StatusInternalError:
		return ReasonInternal
	default:
		return ReasonProtocol
	}
}
