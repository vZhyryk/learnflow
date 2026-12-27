package ws

import "encoding/json"

// ClientMessage is what a client sends; every message carries the access token.
type ClientMessage struct {
	Type      string          `json:"type"`
	Token     string          `json:"token"`
	RequestID string          `json:"request_id"`
	Data      json.RawMessage `json:"data"`
}

// ServerMessage is what the server sends; RequestID echoes the command it answers.
type ServerMessage struct {
	Type      string `json:"type"`
	RequestID string `json:"request_id,omitempty"`
	Data      any    `json:"data,omitempty"`
	Error     string `json:"error,omitempty"`
}
