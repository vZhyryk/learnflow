package notificationsservice

import (
	"context"

	notificationsdomain "learnflow_backend/internal/notifications/domain"
	"learnflow_backend/internal/shared/pagination"
)

type mockRepo struct {
	getUserNotifications func(ctx context.Context, userID string, params pagination.Params, unreadOnly bool) ([]*notificationsdomain.Notification, int, error)
	countUnread          func(ctx context.Context, userID string) (int, error)
	markRead             func(ctx context.Context, id, userID string) error
	markAllRead          func(ctx context.Context, userID string) (int64, error)
}

func (m *mockRepo) GetUserNotifications(ctx context.Context, userID string, params pagination.Params, unreadOnly bool) ([]*notificationsdomain.Notification, int, error) {
	if m.getUserNotifications == nil {
		panic("mockRepo.getUserNotifications not set")
	}
	return m.getUserNotifications(ctx, userID, params, unreadOnly)
}

func (m *mockRepo) CountUnread(ctx context.Context, userID string) (int, error) {
	if m.countUnread == nil {
		panic("mockRepo.countUnread not set")
	}
	return m.countUnread(ctx, userID)
}

func (m *mockRepo) MarkRead(ctx context.Context, id, userID string) error {
	if m.markRead == nil {
		panic("mockRepo.markRead not set")
	}
	return m.markRead(ctx, id, userID)
}

func (m *mockRepo) MarkAllRead(ctx context.Context, userID string) (int64, error) {
	if m.markAllRead == nil {
		panic("mockRepo.markAllRead not set")
	}
	return m.markAllRead(ctx, userID)
}

func newTestService(repo *mockRepo) *Service {
	return New(repo)
}
