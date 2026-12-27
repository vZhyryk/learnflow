package supportservice

import (
	"context"
	"sync"
	"time"

	auditdomain "learnflow_backend/internal/audit/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"
	supportdomain "learnflow_backend/internal/support/domain"
)

var testNow = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

// mockRepo returns the configured chat and err; calls records what was written.
type mockRepo struct {
	chat  *supportdomain.Chat
	errs  map[string]error
	calls []string
	// marked is how many messages MarkRead reports as changed.
	marked int64
	// following is how many messages ListMessagesAfter has; it returns no more than the limit.
	following int
	// stored is what GetMessageByClientID finds from the lookup number foundFrom on.
	stored    *supportdomain.Message
	foundFrom int
	lookups   int
	// missing makes MessageInChat report that the message is not in the chat.
	missing bool
}

func (m *mockRepo) do(name string) error {
	m.calls = append(m.calls, name)
	return m.errs[name]
}

func (m *mockRepo) chatFor(name string) (*supportdomain.Chat, error) {
	if err := m.do(name); err != nil {
		return nil, err
	}
	return m.chat, nil
}

func (m *mockRepo) OpenChatForMessage(context.Context, string) (*supportdomain.Chat, error) {
	return m.chatFor("open")
}
func (m *mockRepo) GetChat(context.Context, string) (*supportdomain.Chat, error) {
	return m.chatFor("get")
}
func (m *mockRepo) GetChatForUpdate(context.Context, string) (*supportdomain.Chat, error) {
	return m.chatFor("lock")
}
func (m *mockRepo) GetOpenChat(context.Context, string) (*supportdomain.Chat, error) {
	return m.chatFor("getOpen")
}
func (m *mockRepo) ListUserChats(context.Context, string, pagination.Params) ([]*supportdomain.ChatSummary, int, error) {
	return []*supportdomain.ChatSummary{{}}, 1, m.do("listUser")
}
func (m *mockRepo) ListChats(context.Context, supportdomain.ChatStatus, pagination.Params) ([]*supportdomain.ChatSummary, int, error) {
	return []*supportdomain.ChatSummary{{}}, 1, m.do("list")
}
func (m *mockRepo) TouchChat(context.Context, string) error  { return m.do("touch") }
func (m *mockRepo) CloseChat(context.Context, string) error  { return m.do("close") }
func (m *mockRepo) ReopenChat(context.Context, string) error { return m.do("reopen") }

func (m *mockRepo) CreateMessage(_ context.Context, chatID, senderID string, msg supportdomain.NewMessage) (*supportdomain.Message, error) {
	if err := m.do("create"); err != nil {
		return nil, err
	}
	return &supportdomain.Message{ID: "message-1", ChatID: chatID, SenderID: senderID, Body: msg.Body}, nil
}
func (m *mockRepo) ListMessages(context.Context, string, pagination.Params) ([]*supportdomain.Message, int, error) {
	return []*supportdomain.Message{{}}, 1, m.do("messages")
}
func (m *mockRepo) ListMessagesAfter(_ context.Context, _, _ string, limit int) ([]*supportdomain.Message, error) {
	return make([]*supportdomain.Message, min(m.following, limit)), m.do("after")
}
func (m *mockRepo) MarkNotificationsRead(context.Context, string, bool) error {
	return m.do("readNotes")
}
func (m *mockRepo) NotifyUser(context.Context, string, string) error { return m.do("notifyUser") }
func (m *mockRepo) MessageInChat(context.Context, string, string) (bool, error) {
	return !m.missing, m.do("inChat")
}
func (m *mockRepo) GetChatSummary(context.Context, string) (*supportdomain.ChatSummary, error) {
	return &supportdomain.ChatSummary{Chat: *m.chat}, m.do("summary")
}
func (m *mockRepo) GetMessageByClientID(context.Context, string, string) (*supportdomain.Message, bool, error) {
	m.lookups++
	if err := m.do("byClientID"); err != nil {
		return nil, false, err
	}
	if m.stored == nil || m.lookups < m.foundFrom {
		return nil, false, nil
	}
	return m.stored, true, nil
}
func (m *mockRepo) MarkRead(context.Context, string, string, bool) (int64, error) {
	return m.marked, m.do("read")
}
func (m *mockRepo) CountUnread(context.Context, string) (int, error) { return 3, m.do("unread") }
func (m *mockRepo) NotifyStaff(context.Context, string, string) error {
	return m.do("notify")
}

func newTestRepo(status supportdomain.ChatStatus) *mockRepo {
	return &mockRepo{chat: &supportdomain.Chat{ID: "chat-1", UserID: "user-1", Status: status}, errs: map[string]error{}, marked: 2, following: 1}
}

func newTestService(repo *mockRepo, actions *[]*auditdomain.AdminAction) *Service {
	s := New(repo, testutil.CapturingAdminActions(actions, nil), testutil.NoopTransactor{}, &mockBroadcaster{}, 0)
	s.now = func() time.Time { return testNow }
	return s
}

// mockBroadcaster records what was broadcast; the parallel tests call it from several goroutines.
type mockBroadcaster struct {
	mu     sync.Mutex
	events []supportdomain.Event
}

func (m *mockBroadcaster) Broadcast(_ context.Context, event supportdomain.Event) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, event)
}

// failingCommit runs fn and then fails, as a COMMIT that is rejected would.
type failingCommit struct{}

func (failingCommit) InTransaction(ctx context.Context, fn func(context.Context) error) error {
	if err := fn(ctx); err != nil {
		return err
	}
	return testutil.ErrDBUnexpected
}
