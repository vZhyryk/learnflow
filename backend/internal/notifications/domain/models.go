package notificationsdomain

import (
	"encoding/json"
	"time"
)

// Notification is one in-app notification of a user, as shown in the notification inbox.
type Notification struct {
	ID        string          `json:"id"`
	Kind      string          `json:"kind"`
	Title     *string         `json:"title"`
	Body      *string         `json:"body"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	ReadAt    *time.Time      `json:"read_at"`
	CreatedAt time.Time       `json:"created_at"`
}

// Inbox is a page of a user's notifications with the totals the inbox badge needs.
type Inbox struct {
	Notifications []*Notification `json:"notifications"`
	Total         int             `json:"total"`
	UnreadCount   int             `json:"unread_count"`
}
