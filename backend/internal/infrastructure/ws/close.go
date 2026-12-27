package ws

import (
	"errors"
	"fmt"
	"net"
	"net/http"

	"learnflow_backend/internal/infrastructure/logger"
	appcontext "learnflow_backend/internal/shared/context"

	"github.com/coder/websocket"
)

// CloseNow drops the connection without a close handshake; an already closed one is not an error, so it is safe to defer.
func CloseNow(conn *websocket.Conn, lg *logger.Logger, r *http.Request) {
	if err := conn.CloseNow(); err != nil && !errors.Is(err, net.ErrClosed) {
		logCloseError(lg, r, "ws.CloseNow", err)
	}
}

// Close performs the close handshake with the given status and reason.
func Close(conn *websocket.Conn, lg *logger.Logger, r *http.Request, code websocket.StatusCode, reason string) {
	if err := conn.Close(code, reason); err != nil && !errors.Is(err, net.ErrClosed) {
		logCloseError(lg, r, "ws.Close", err)
	}
}

func logCloseError(lg *logger.Logger, r *http.Request, op string, err error) {
	lg.Error(fmt.Errorf("%s: %w", op, err), map[string]any{
		"path":       r.URL.Path,
		"ip":         appcontext.IPAddressFromContext(r.Context()),
		"request_id": appcontext.RequestIDFromContext(r.Context()),
	})
}
