package notificationsrepository

import (
	"context"
	"fmt"

	notificationsdomain "learnflow_backend/internal/notifications/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/repository"
)

// GetUserNotifications returns a page of the user's in-app notifications, newest first, and their total;
// with unreadOnly it lists and counts only the notifications that are not read yet.
func (rep *Repository) GetUserNotifications(ctx context.Context, userID string, params pagination.Params, unreadOnly bool) ([]*notificationsdomain.Notification, int, error) {
	return repository.GetCountAndParseListWithArgs(ctx, &rep.BaseRepository, getUserNotificationsSQL, countUserNotificationsSQL,
		"GetUserNotifications", &params, scanNotification, []any{userID, unreadOnly})
}

// CountUnread returns how many in-app notifications of the user are not read yet.
func (rep *Repository) CountUnread(ctx context.Context, userID string) (int, error) {
	var unread int
	if err := rep.QueryRunner(ctx).QueryRow(ctx, countUnreadSQL, userID).Scan(&unread); err != nil {
		return 0, fmt.Errorf("repository.CountUnread: %w", err)
	}

	return unread, nil
}

// MarkRead marks one notification as read; marking an already read one is not an error.
func (rep *Repository) MarkRead(ctx context.Context, id, userID string) error {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, markReadSQL, id, userID)
	if err != nil {
		return fmt.Errorf("repository.MarkRead: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return notificationsdomain.ErrNotificationNotFound
	}

	return nil
}

// MarkAllRead marks every unread notification of the user as read and returns how many it changed.
func (rep *Repository) MarkAllRead(ctx context.Context, userID string) (int64, error) {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, markAllReadSQL, userID)
	if err != nil {
		return 0, fmt.Errorf("repository.MarkAllRead: %w", err)
	}

	return tag.RowsAffected(), nil
}
