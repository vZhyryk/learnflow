package supportdomain

// EventType names what happened in a chat.
type EventType string

// Chat events delivered to the participants in real time.
const (
	EventMessage EventType = "message"
	EventRead    EventType = "read"
	EventStatus  EventType = "status"
)

// ReadReceipt says that one side read the other's messages up to UpTo.
type ReadReceipt struct {
	ChatID string `json:"chat_id"`
	UpTo   string `json:"up_to"`
	Count  int64  `json:"count"`
	// ByStaff is the side that read.
	ByStaff bool `json:"by_staff"`
}

// StatusChange is the new status of a chat.
type StatusChange struct {
	ChatID string     `json:"chat_id"`
	Status ChatStatus `json:"status"`
}

// Event is one committed change; ChatUserID and the staff receive it. The field matching Type is set.
type Event struct {
	Type       EventType
	ChatUserID string
	Message    *Message
	Read       *ReadReceipt
	Status     *StatusChange
}
