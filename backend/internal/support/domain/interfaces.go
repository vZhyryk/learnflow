package supportdomain

import (
	"context"

	auditdomain "learnflow_backend/internal/audit/domain"
	"learnflow_backend/internal/shared/pagination"
)

// Repository persists support chats and messages.
type Repository interface {
	// OpenChatForMessage returns the user's open chat, creating it when there is none; it locks the row and bumps updated_at.
	OpenChatForMessage(ctx context.Context, userID string) (*Chat, error)
	GetChat(ctx context.Context, chatID string) (*Chat, error)
	// GetChatForUpdate is GetChat that locks the row until the transaction ends.
	GetChatForUpdate(ctx context.Context, chatID string) (*Chat, error)
	GetOpenChat(ctx context.Context, userID string) (*Chat, error)
	GetChatSummary(ctx context.Context, chatID string) (*ChatSummary, error)
	ListUserChats(ctx context.Context, userID string, params pagination.Params) ([]*ChatSummary, int, error)
	// ListChats lists every user's chats, open first; an empty status means both.
	ListChats(ctx context.Context, status ChatStatus, params pagination.Params) ([]*ChatSummary, int, error)
	TouchChat(ctx context.Context, chatID string) error
	CloseChat(ctx context.Context, chatID string) error
	ReopenChat(ctx context.Context, chatID string) error

	CreateMessage(ctx context.Context, chatID, senderID string, msg NewMessage) (*Message, error)
	// GetMessageByClientID finds what the sender has already stored under clientID.
	GetMessageByClientID(ctx context.Context, senderID, clientID string) (msg *Message, found bool, err error)
	MessageInChat(ctx context.Context, chatID, messageID string) (bool, error)
	// ListMessages returns a page of the chat's messages, newest first, and their total.
	ListMessages(ctx context.Context, chatID string, params pagination.Params) ([]*Message, int, error)
	// ListMessagesAfter returns the messages that follow afterID, oldest first.
	ListMessagesAfter(ctx context.Context, chatID, afterID string, limit int) ([]*Message, error)
	// MarkNotificationsRead marks one side's notifications of the chat read once that side has nothing unread.
	MarkNotificationsRead(ctx context.Context, chatID string, readerIsStaff bool) error
	// MarkRead marks the other side's messages up to upToID as read and returns how many changed.
	MarkRead(ctx context.Context, chatID, upToID string, readerIsStaff bool) (int64, error)
	// CountUnread counts the staff messages the user has not read, across all their chats.
	CountUnread(ctx context.Context, userID string) (int, error)
	// NotifyStaff writes the in-app notification of a new user message for every active admin and subadmin.
	NotifyStaff(ctx context.Context, chatID, messageID string) error
	// NotifyUser writes an in-app notification for the chat owner who has no unread one for the chat.
	NotifyUser(ctx context.Context, chatID, messageID string) error
}

// Service is the support chat use-case layer behind the REST routes.
type Service interface {
	GetOpenChat(ctx context.Context, userID string) (*Chat, error)
	// GetChat returns any user's chat, for the staff.
	GetChat(ctx context.Context, chatID string) (*ChatSummary, error)
	GetUserChats(ctx context.Context, userID string, params pagination.Params) ([]*ChatSummary, int, error)
	GetChats(ctx context.Context, status ChatStatus, params pagination.Params) ([]*ChatSummary, int, error)
	GetMessages(ctx context.Context, chatID string, actor Actor, params pagination.Params) ([]*Message, int, error)
	GetMessagesAfter(ctx context.Context, chatID, afterID string, actor Actor) (list []*Message, hasMore bool, err error)
	CountUnread(ctx context.Context, userID string) (int, error)
	Close(ctx context.Context, chatID, adminID string) error
	Reopen(ctx context.Context, chatID string, actor Actor) error
}

// SocketService is what the chat WebSocket writes through.
type SocketService interface {
	SendUserMessage(ctx context.Context, userID string, msg NewMessage) (*Message, error)
	SendStaffMessage(ctx context.Context, chatID, staffID string, msg NewMessage) (*Message, error)
	MarkRead(ctx context.Context, chatID, upToID string, actor Actor) (int64, error)
}

// AdminActionRepository persists the admin audit trail.
type AdminActionRepository interface {
	CreateAdminAction(ctx context.Context, action *auditdomain.AdminAction) error
}

// Transactor runs fn inside one database transaction.
type Transactor interface {
	InTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

// Broadcaster shows committed events to connected participants; unlike events.Publisher it queues nothing and
// a delivery problem never fails the operation.
type Broadcaster interface {
	Broadcast(ctx context.Context, event Event)
}
