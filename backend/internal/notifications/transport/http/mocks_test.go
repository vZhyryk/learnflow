package notificationshttp_test

import (
	"context"
	"net/http"

	notificationsdomain "learnflow_backend/internal/notifications/domain"
	notificationshttp "learnflow_backend/internal/notifications/transport/http"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	"github.com/justinas/alice"
)

type mockService struct {
	getInbox    func(ctx context.Context, userID string, params pagination.Params, unreadOnly bool) (*notificationsdomain.Inbox, error)
	markRead    func(ctx context.Context, id, userID string) error
	markAllRead func(ctx context.Context, userID string) (int64, error)
}

func (m *mockService) GetInbox(ctx context.Context, userID string, params pagination.Params, unreadOnly bool) (*notificationsdomain.Inbox, error) {
	if m.getInbox == nil {
		panic("mockService.getInbox not set")
	}
	return m.getInbox(ctx, userID, params, unreadOnly)
}

func (m *mockService) MarkRead(ctx context.Context, id, userID string) error {
	if m.markRead == nil {
		panic("mockService.markRead not set")
	}
	return m.markRead(ctx, id, userID)
}

func (m *mockService) MarkAllRead(ctx context.Context, userID string) (int64, error) {
	if m.markAllRead == nil {
		panic("mockService.markAllRead not set")
	}
	return m.markAllRead(ctx, userID)
}

func newMux(svc *mockService) *http.ServeMux {
	mux := http.NewServeMux()
	notificationshttp.NewHTTPHandler(svc, testutil.NewTestLogger()).RegisterRoutes(mux, alice.New())

	return mux
}
