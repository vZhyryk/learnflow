package supportrepository

import (
	"context"
	"errors"
	"testing"

	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"
	supportdomain "learnflow_backend/internal/support/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

func TestChatReads(t *testing.T) {
	ctx := context.Background()

	Convey("Given the single chat reads", t, func() {
		reads := map[string]func(*Repository) (*supportdomain.Chat, error){
			"open for message": func(r *Repository) (*supportdomain.Chat, error) { return r.OpenChatForMessage(ctx, "user-1") },
			"by id":            func(r *Repository) (*supportdomain.Chat, error) { return r.GetChat(ctx, "chat-1") },
			"for update":       func(r *Repository) (*supportdomain.Chat, error) { return r.GetChatForUpdate(ctx, "chat-1") },
			"open one":         func(r *Repository) (*supportdomain.Chat, error) { return r.GetOpenChat(ctx, "user-1") },
		}

		for name, read := range reads {
			Convey("When reading "+name, func() {
				chat, err := read(newTestRepo(rowRunner(fakeChatScan(fakeChat()))))
				So(err, ShouldBeNil)
				So(chat, ShouldResemble, fakeChat())

				_, err = read(newTestRepo(rowRunner(func(...any) error { return pgx.ErrNoRows })))
				So(errors.Is(err, supportdomain.ErrChatNotFound), ShouldBeTrue)

				_, err = read(newTestRepo(rowRunner(func(...any) error { return testutil.ErrDBUnexpected })))
				So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)
			})
		}
	})
}

func TestChatWrites(t *testing.T) {
	ctx := context.Background()

	Convey("Given the chat status writes", t, func() {
		writes := []struct {
			name   string
			write  func(*Repository) error
			noRows error
		}{
			{"touch", func(r *Repository) error { return r.TouchChat(ctx, "chat-1") }, supportdomain.ErrChatNotFound},
			{"close", func(r *Repository) error { return r.CloseChat(ctx, "chat-1") }, supportdomain.ErrChatClosed},
			{"reopen", func(r *Repository) error { return r.ReopenChat(ctx, "chat-1") }, supportdomain.ErrChatAlreadyOpen},
		}

		for _, w := range writes {
			Convey("When running "+w.name, func() {
				So(w.write(newTestRepo(execRunner("UPDATE 1", nil))), ShouldBeNil)
				So(errors.Is(w.write(newTestRepo(execRunner("UPDATE 0", nil))), w.noRows), ShouldBeTrue)

				err := w.write(newTestRepo(execRunner("", testutil.ErrDBUnexpected)))
				So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)

				taken := &pgconn.PgError{Code: "23505", ConstraintName: openChatConstraint}
				So(errors.Is(w.write(newTestRepo(execRunner("", taken))), supportdomain.ErrOpenChatExists), ShouldBeTrue)
			})
		}
	})
}

func TestCreateMessage(t *testing.T) {
	ctx := context.Background()

	Convey("Given CreateMessage", t, func() {
		Convey("When the message is stored, a missing quote is passed as NULL", func() {
			var args []any
			runner := &testutil.MockQueryRunner{QueryRowFn: func(_ context.Context, _ string, a ...any) pgx.Row {
				args = a
				return &testutil.MockRow{ScanFn: fakeMessageScan(fakeMessage())}
			}}

			got, err := newTestRepo(runner).CreateMessage(ctx, "chat-1", "user-1", supportdomain.NewMessage{Body: "hi"})
			So(err, ShouldBeNil)
			So(got, ShouldResemble, fakeMessage())
			So(args[3], ShouldBeNil)

			_, err = newTestRepo(runner).CreateMessage(ctx, "chat-1", "user-1", supportdomain.NewMessage{Body: "hi", ReplyToMessageID: "message-0"})
			So(err, ShouldBeNil)
			replyTo, ok := args[3].(*string)
			So(ok, ShouldBeTrue)
			So(*replyTo, ShouldEqual, "message-0")
		})

		Convey("When the quoted message is from another chat", func() {
			fk := &pgconn.PgError{Code: "23503", ConstraintName: replyConstraint}
			_, err := newTestRepo(rowRunner(func(...any) error { return fk })).CreateMessage(ctx, "chat-1", "user-1", supportdomain.NewMessage{})
			So(errors.Is(err, supportdomain.ErrInvalidReply), ShouldBeTrue)
		})

		Convey("When the insert fails", func() {
			_, err := newTestRepo(rowRunner(func(...any) error { return testutil.ErrDBUnexpected })).CreateMessage(ctx, "chat-1", "user-1", supportdomain.NewMessage{})
			So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)
		})
	})
}

func TestMessageCountsAndMarks(t *testing.T) {
	ctx := context.Background()

	Convey("Given MarkRead, CountUnread and NotifyStaff", t, func() {
		Convey("When they succeed", func() {
			changed, err := newTestRepo(execRunner("UPDATE 3", nil)).MarkRead(ctx, "chat-1", "message-1", true)
			So(err, ShouldBeNil)
			So(changed, ShouldEqual, 3)

			unread, err := newTestRepo(rowRunner(func(dest ...any) error {
				*testutil.CastInt(dest[0], 0) = 4
				return nil
			})).CountUnread(ctx, "user-1")
			So(err, ShouldBeNil)
			So(unread, ShouldEqual, 4)

			So(newTestRepo(execRunner("INSERT 0 2", nil)).NotifyStaff(ctx, "chat-1", "message-1"), ShouldBeNil)
		})

		Convey("When the database fails", func() {
			repo := newTestRepo(execRunner("", testutil.ErrDBUnexpected))
			_, err := repo.MarkRead(ctx, "chat-1", "message-1", false)
			So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)
			So(errors.Is(repo.NotifyStaff(ctx, "chat-1", "message-1"), testutil.ErrDBUnexpected), ShouldBeTrue)

			_, err = newTestRepo(rowRunner(func(...any) error { return testutil.ErrDBUnexpected })).CountUnread(ctx, "user-1")
			So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)
		})
	})
}

func TestLists(t *testing.T) {
	ctx := context.Background()
	params := pagination.NewParams(1, 20)

	Convey("Given the list reads", t, func() {
		summary := &supportdomain.ChatSummary{Chat: *fakeChat(), UserName: "Ivan", UnreadCount: 2}
		listRunner := func(scan func(...any) error) *testutil.MockQueryRunner {
			runner := rowRunner(func(dest ...any) error {
				*testutil.CastInt(dest[0], 0) = 1
				return nil
			})
			runner.QueryFn = func(context.Context, string, ...any) (pgx.Rows, error) {
				return &testutil.MockRows{Rows: []*testutil.MockRow{{ScanFn: scan}}}, nil
			}
			return runner
		}
		failing := func(...any) error { return testutil.ErrDBUnexpected }

		Convey("When listing chats", func() {
			repo := newTestRepo(listRunner(fakeSummaryScan(summary)))
			own, total, err := repo.ListUserChats(ctx, "user-1", params)
			So(err, ShouldBeNil)
			So(total, ShouldEqual, 1)
			So(own, ShouldResemble, []*supportdomain.ChatSummary{summary})

			all, _, err := repo.ListChats(ctx, supportdomain.ChatOpen, params)
			So(err, ShouldBeNil)
			So(all, ShouldResemble, []*supportdomain.ChatSummary{summary})

			_, _, err = newTestRepo(listRunner(failing)).ListChats(ctx, "", params)
			So(err.Error(), ShouldContainSubstring, "scan")
		})

		Convey("When listing messages", func() {
			repo := newTestRepo(listRunner(fakeMessageScan(fakeMessage())))
			page, total, err := repo.ListMessages(ctx, "chat-1", params)
			So(err, ShouldBeNil)
			So(total, ShouldEqual, 1)
			So(page, ShouldResemble, []*supportdomain.Message{fakeMessage()})

			after, err := repo.ListMessagesAfter(ctx, "chat-1", "message-0", supportdomain.MaxMessagesAfter)
			So(err, ShouldBeNil)
			So(after, ShouldResemble, []*supportdomain.Message{fakeMessage()})

			_, err = newTestRepo(listRunner(failing)).ListMessagesAfter(ctx, "chat-1", "message-0", 1)
			So(err.Error(), ShouldContainSubstring, "scan")
		})
	})
}
