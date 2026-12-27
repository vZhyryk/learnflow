package testutil

import (
	"context"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

// DialSocket opens a WebSocket to an http test server URL; the connection is dropped when the test ends.
func DialSocket(ctx context.Context, t *testing.T, url string) *websocket.Conn {
	t.Helper()

	client, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http"), nil)
	if err != nil {
		t.Fatalf("testutil.DialSocket: %v", err)
	}
	if resp.Body != nil {
		if err := resp.Body.Close(); err != nil {
			t.Log(err)
		}
	}
	t.Cleanup(func() { client.CloseNow() }) //nolint:errcheck,gosec // test cleanup

	return client
}
