// Package supportdomain holds the support chat entities, rules and ports.
package supportdomain

import (
	"strings"
	"time"
	"unicode/utf8"

	"learnflow_backend/internal/shared/validator"
)

// ChatStatus is a support_chats.status value.
type ChatStatus string

// Chat statuses.
const (
	ChatOpen   ChatStatus = "open"
	ChatClosed ChatStatus = "closed"
)

const (
	// MaxBodyLength is the longest message body, in characters.
	MaxBodyLength = 4000
	// DefaultReopenWindow is how long after closing a user may reopen their own chat.
	DefaultReopenWindow = 30 * 24 * time.Hour
	// MaxMessagesAfter caps one catch-up read after a reconnect.
	MaxMessagesAfter = 100
)

// Chat is one support request of a user.
type Chat struct {
	ID        string     `json:"id"`
	UserID    string     `json:"user_id"`
	Status    ChatStatus `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	ClosedAt  *time.Time `json:"closed_at"`
}

// ChatSummary is a chat as shown in a list; UnreadCount counts the other side's unread messages.
type ChatSummary struct {
	Chat
	UserName    string `json:"user_name"`
	UnreadCount int    `json:"unread_count"`
}

// Message is one message of a chat; the reply fields are set when it quotes another message.
type Message struct {
	ID               string     `json:"id"`
	ChatID           string     `json:"chat_id"`
	SenderID         string     `json:"sender_id"`
	FromStaff        bool       `json:"from_staff"`
	Body             string     `json:"body"`
	ReadAt           *time.Time `json:"read_at"`
	CreatedAt        time.Time  `json:"created_at"`
	ReplyToMessageID *string    `json:"reply_to_message_id,omitempty"`
	ReplyToBody      *string    `json:"reply_to_body,omitempty"`
	ReplyToFromStaff *bool      `json:"reply_to_from_staff,omitempty"`
}

// Actor is the authenticated caller; Staff is true for admin and subadmin acting as support.
type Actor struct {
	ID    string
	Staff bool
}

// VisibleTo reports whether actor may see the chat: the staff see every chat, a user only their own.
func (c *Chat) VisibleTo(actor Actor) bool {
	return actor.Staff || c.UserID == actor.ID
}

// NewMessage is the client-supplied part of a message.
type NewMessage struct {
	Body             string `json:"body"`
	ReplyToMessageID string `json:"reply_to_message_id"`
	// ClientID is the client's own UUID of this message; sending it again stores nothing new.
	ClientID string `json:"client_id"`
}

// Validate trims the body and checks its length and the quoted message id.
func (m *NewMessage) Validate() error {
	m.Body = strings.TrimSpace(m.Body)
	if m.Body == "" || strings.ContainsRune(m.Body, 0) {
		return ErrEmptyMessage
	}
	if utf8.RuneCountInString(m.Body) > MaxBodyLength {
		return ErrMessageTooLong
	}
	if m.ReplyToMessageID != "" && !validator.IsValidUUID(m.ReplyToMessageID) {
		return ErrInvalidReply
	}
	if m.ClientID != "" && !validator.IsValidUUID(m.ClientID) {
		return ErrInvalidClientID
	}
	return nil
}
