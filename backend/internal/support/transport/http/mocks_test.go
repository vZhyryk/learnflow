package supporthttp_test

import (
	"context"
	"net/http"

	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"
	supportdomain "learnflow_backend/internal/support/domain"
	supporthttp "learnflow_backend/internal/support/transport/http"

	"github.com/justinas/alice"
)

// mockService records the last call and returns err from every method.
type mockService struct {
	err    error
	call   string
	chatID string
	actor  supportdomain.Actor
	status supportdomain.ChatStatus
	after  string
}

func (m *mockService) GetOpenChat(_ context.Context, userID string) (*supportdomain.Chat, error) {
	m.call, m.actor.ID = "open", userID
	return nil, m.err
}

func (m *mockService) GetChat(_ context.Context, chatID string) (*supportdomain.ChatSummary, error) {
	m.call, m.chatID = "chat", chatID
	return &supportdomain.ChatSummary{}, m.err
}

func (m *mockService) GetUserChats(_ context.Context, userID string, _ pagination.Params) ([]*supportdomain.ChatSummary, int, error) {
	m.call, m.actor.ID = "userChats", userID
	return []*supportdomain.ChatSummary{{}}, 1, m.err
}

func (m *mockService) GetChats(_ context.Context, status supportdomain.ChatStatus, _ pagination.Params) ([]*supportdomain.ChatSummary, int, error) {
	m.call, m.status = "chats", status
	return []*supportdomain.ChatSummary{{}}, 1, m.err
}

func (m *mockService) GetMessages(_ context.Context, chatID string, actor supportdomain.Actor, _ pagination.Params) ([]*supportdomain.Message, int, error) {
	m.call, m.chatID, m.actor = "messages", chatID, actor
	return []*supportdomain.Message{{}}, 1, m.err
}

func (m *mockService) GetMessagesAfter(_ context.Context, chatID, afterID string, actor supportdomain.Actor) ([]*supportdomain.Message, bool, error) {
	m.call, m.chatID, m.after, m.actor = "after", chatID, afterID, actor
	return []*supportdomain.Message{{}}, true, m.err
}

func (m *mockService) CountUnread(_ context.Context, userID string) (int, error) {
	m.call, m.actor.ID = "unread", userID
	return 3, m.err
}

func (m *mockService) Close(_ context.Context, chatID, adminID string) error {
	m.call, m.chatID, m.actor.ID = "close", chatID, adminID
	return m.err
}

func (m *mockService) Reopen(_ context.Context, chatID string, actor supportdomain.Actor) error {
	m.call, m.chatID, m.actor = "reopen", chatID, actor
	return m.err
}

func newMux(svc *mockService) *http.ServeMux {
	mux := http.NewServeMux()
	supporthttp.NewHTTPHandler(svc, testutil.NewTestLogger()).RegisterRoutes(mux, alice.New(), alice.New())
	return mux
}
