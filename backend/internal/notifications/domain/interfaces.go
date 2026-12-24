package notificationsdomain

import (
	"context"

	"learnflow_backend/internal/shared/pagination"
)

// NotificationRepository reads and marks a user's in-app notifications; every method is scoped to the owning user.
type NotificationRepository interface {
	// GetUserNotifications returns a page of the user's in-app notifications, newest first, and their total;
	// with unreadOnly it lists and counts only the notifications that are not read yet.
	GetUserNotifications(ctx context.Context, userID string, params pagination.Params, unreadOnly bool) ([]*Notification, int, error)
	// CountUnread returns how many in-app notifications of the user are not read yet.
	CountUnread(ctx context.Context, userID string) (int, error)
	// MarkRead marks one notification as read; marking an already read one is not an error.
	MarkRead(ctx context.Context, id, userID string) error
	// MarkAllRead marks every unread notification of the user as read and returns how many it changed.
	MarkAllRead(ctx context.Context, userID string) (int64, error)
}

// Service is the notifications use-case layer.
type Service interface {
	GetInbox(ctx context.Context, userID string, params pagination.Params, unreadOnly bool) (*Inbox, error)
	MarkRead(ctx context.Context, id, userID string) error
	MarkAllRead(ctx context.Context, userID string) (int64, error)
}
