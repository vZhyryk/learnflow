package notificationsservice

import (
	"context"
	"fmt"

	notificationsdomain "learnflow_backend/internal/notifications/domain"
	"learnflow_backend/internal/shared/pagination"
)

// Service implements notificationsdomain.Service.
type Service struct {
	repo notificationsdomain.NotificationRepository
}

var _ notificationsdomain.Service = (*Service)(nil)

// New returns a new Service wired to the given repository.
func New(repo notificationsdomain.NotificationRepository) *Service {
	return &Service{repo: repo}
}

// GetInbox returns a page of the user's notifications together with the total and the unread count;
// with unreadOnly the page and the total cover only unread notifications, so the total is the unread count.
func (s *Service) GetInbox(ctx context.Context, userID string, params pagination.Params, unreadOnly bool) (*notificationsdomain.Inbox, error) {
	// The page, its total and the unread count are separate reads without a shared snapshot; a notification arriving in
	// between shifts the counts by one until the next request, which is acceptable for a bell badge.
	list, total, err := s.repo.GetUserNotifications(ctx, userID, params, unreadOnly)
	if err != nil {
		return nil, fmt.Errorf("service.GetInbox: %w", err)
	}

	if unreadOnly {
		return &notificationsdomain.Inbox{Notifications: list, Total: total, UnreadCount: total}, nil
	}

	unread, err := s.repo.CountUnread(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("service.GetInbox: %w", err)
	}

	return &notificationsdomain.Inbox{Notifications: list, Total: total, UnreadCount: unread}, nil
}

// MarkRead marks one of the user's notifications as read.
func (s *Service) MarkRead(ctx context.Context, id, userID string) error {
	if err := s.repo.MarkRead(ctx, id, userID); err != nil {
		return fmt.Errorf("service.MarkRead: %w", err)
	}
	return nil
}

// MarkAllRead marks every unread notification of the user as read and returns how many it changed.
func (s *Service) MarkAllRead(ctx context.Context, userID string) (int64, error) {
	marked, err := s.repo.MarkAllRead(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("service.MarkAllRead: %w", err)
	}
	return marked, nil
}
