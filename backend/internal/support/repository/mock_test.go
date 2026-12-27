package supportrepository

import (
	"context"
	"time"

	"learnflow_backend/internal/shared/repository"
	"learnflow_backend/internal/shared/testutil"
	supportdomain "learnflow_backend/internal/support/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var testTime = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

func newTestRepo(runner *testutil.MockQueryRunner) *Repository {
	return &Repository{repository.BaseRepository{DB: runner}}
}

func rowRunner(scan func(dest ...any) error) *testutil.MockQueryRunner {
	return &testutil.MockQueryRunner{QueryRowFn: func(context.Context, string, ...any) pgx.Row {
		return &testutil.MockRow{ScanFn: scan}
	}}
}

func execRunner(tag string, err error) *testutil.MockQueryRunner {
	return &testutil.MockQueryRunner{ExecFn: func(context.Context, string, ...any) (pgconn.CommandTag, error) {
		return pgconn.NewCommandTag(tag), err
	}}
}

func fakeChat() *supportdomain.Chat {
	return &supportdomain.Chat{ID: "chat-1", UserID: "user-1", Status: supportdomain.ChatClosed,
		CreatedAt: testTime, UpdatedAt: testTime, ClosedAt: &testTime}
}

// fakeChatScan fills the columns shared by scanChat and scanChatSummary.
func fakeChatScan(c *supportdomain.Chat) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[0], 0) = c.ID
		*testutil.CastStr(dest[1], 1) = c.UserID
		*testutil.CastEnum[supportdomain.ChatStatus](dest[2], 2) = c.Status
		*testutil.CastTime(dest[3], 3) = c.CreatedAt
		*testutil.CastTime(dest[4], 4) = c.UpdatedAt
		*testutil.CastPtrTime(dest[5], 5) = c.ClosedAt
		return nil
	}
}

func fakeSummaryScan(s *supportdomain.ChatSummary) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[6], 6) = s.UserName
		*testutil.CastInt(dest[7], 7) = s.UnreadCount
		return fakeChatScan(&s.Chat)(dest...)
	}
}

func fakeMessage() *supportdomain.Message {
	replyTo, replyBody := "message-0", "quoted"
	return &supportdomain.Message{ID: "message-1", ChatID: "chat-1", SenderID: "user-1", FromStaff: true, Body: "hi",
		ReadAt: &testTime, CreatedAt: testTime, ReplyToMessageID: &replyTo, ReplyToBody: &replyBody}
}

func fakeMessageScan(m *supportdomain.Message) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[0], 0) = m.ID
		*testutil.CastStr(dest[1], 1) = m.ChatID
		*testutil.CastStr(dest[2], 2) = m.SenderID
		*testutil.CastBool(dest[3], 3) = m.FromStaff
		*testutil.CastStr(dest[4], 4) = m.Body
		*testutil.CastPtrTime(dest[5], 5) = m.ReadAt
		*testutil.CastTime(dest[6], 6) = m.CreatedAt
		*testutil.CastPtrStr(dest[7], 7) = m.ReplyToMessageID
		*testutil.CastPtrStr(dest[8], 8) = m.ReplyToBody
		*testutil.CastPtrBool(dest[9], 9) = m.ReplyToFromStaff
		return nil
	}
}
