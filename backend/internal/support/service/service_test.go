package supportservice

import (
	"context"
	"errors"
	"testing"
	"time"

	auditdomain "learnflow_backend/internal/audit/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"
	supportdomain "learnflow_backend/internal/support/domain"

	. "github.com/smartystreets/goconvey/convey"
)

const messageID = "3f1b6a52-7a0e-4f55-9d55-0d7a3a1f2b10"

var (
	owner    = supportdomain.Actor{ID: "user-1"}
	stranger = supportdomain.Actor{ID: "user-2"}
	staff    = supportdomain.Actor{ID: "admin-1", Staff: true}
)

func TestSendMessages(t *testing.T) {
	ctx := context.Background()

	Convey("Given an open chat", t, func() {
		repo := newTestRepo(supportdomain.ChatOpen)
		var actions []*auditdomain.AdminAction
		s := newTestService(repo, &actions)

		Convey("When the user writes, the chat is opened, the message stored and the staff notified", func() {
			got, err := s.SendUserMessage(ctx, "user-1", supportdomain.NewMessage{Body: " hi "})
			So(err, ShouldBeNil)
			So(got.Body, ShouldEqual, "hi")
			So(got.SenderID, ShouldEqual, "user-1")
			So(repo.calls, ShouldResemble, []string{"open", "create", "notify"})
		})

		Convey("When the staff replies, nobody is notified in the app", func() {
			got, err := s.SendStaffMessage(ctx, "chat-1", "admin-1", supportdomain.NewMessage{Body: "hi"})
			So(err, ShouldBeNil)
			So(got.SenderID, ShouldEqual, "admin-1")
			So(repo.calls, ShouldResemble, []string{"lock", "create", "touch"})
		})

		Convey("When the body is empty, nothing is written", func() {
			_, userErr := s.SendUserMessage(ctx, "user-1", supportdomain.NewMessage{})
			_, staffErr := s.SendStaffMessage(ctx, "chat-1", "admin-1", supportdomain.NewMessage{})
			So(errors.Is(userErr, supportdomain.ErrEmptyMessage), ShouldBeTrue)
			So(errors.Is(staffErr, supportdomain.ErrEmptyMessage), ShouldBeTrue)
			So(repo.calls, ShouldBeEmpty)
		})

		Convey("When a step fails, the error is returned", func() {
			for _, step := range []string{"open", "create", "notify"} {
				repo.errs = map[string]error{step: testutil.ErrDBUnexpected}
				_, err := s.SendUserMessage(ctx, "user-1", supportdomain.NewMessage{Body: "hi"})
				So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)
			}
			for _, step := range []string{"lock", "create", "touch"} {
				repo.errs = map[string]error{step: testutil.ErrDBUnexpected}
				_, err := s.SendStaffMessage(ctx, "chat-1", "admin-1", supportdomain.NewMessage{Body: "hi"})
				So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)
			}
		})

		Convey("When the chat is closed, the staff cannot reply", func() {
			repo.chat.Status = supportdomain.ChatClosed
			_, err := s.SendStaffMessage(ctx, "chat-1", "admin-1", supportdomain.NewMessage{Body: "hi"})
			So(errors.Is(err, supportdomain.ErrChatClosed), ShouldBeTrue)
		})
	})
}

func TestReadsAreScopedToTheOwner(t *testing.T) {
	ctx := context.Background()

	Convey("Given a chat of user-1", t, func() {
		repo := newTestRepo(supportdomain.ChatOpen)
		var actions []*auditdomain.AdminAction
		s := newTestService(repo, &actions)

		reads := map[string]func(supportdomain.Actor) error{
			"messages": func(a supportdomain.Actor) error {
				_, _, err := s.GetMessages(ctx, "chat-1", a, pagination.NewParams(1, 20))
				return err
			},
			"after": func(a supportdomain.Actor) error {
				_, _, err := s.GetMessagesAfter(ctx, "chat-1", messageID, a)
				return err
			},
			"read": func(a supportdomain.Actor) error {
				_, err := s.MarkRead(ctx, "chat-1", messageID, a)
				return err
			},
		}

		for step, read := range reads {
			Convey("When reading "+step, func() {
				So(read(owner), ShouldBeNil)
				So(read(staff), ShouldBeNil)
				So(errors.Is(read(stranger), supportdomain.ErrChatNotFound), ShouldBeTrue)

				repo.errs = map[string]error{step: testutil.ErrDBUnexpected}
				So(errors.Is(read(owner), testutil.ErrDBUnexpected), ShouldBeTrue)

				repo.errs = map[string]error{"get": testutil.ErrDBUnexpected}
				So(errors.Is(read(owner), testutil.ErrDBUnexpected), ShouldBeTrue)
			})
		}

		Convey("When the message id is not a UUID", func() {
			_, _, afterErr := s.GetMessagesAfter(ctx, "chat-1", "x", owner)
			_, readErr := s.MarkRead(ctx, "chat-1", "x", owner)
			So(errors.Is(afterErr, supportdomain.ErrInvalidMessageID), ShouldBeTrue)
			So(errors.Is(readErr, supportdomain.ErrInvalidMessageID), ShouldBeTrue)
		})
	})
}

func TestChatLists(t *testing.T) {
	ctx := context.Background()
	params := pagination.NewParams(1, 20)

	Convey("Given the list use cases", t, func() {
		repo := newTestRepo(supportdomain.ChatOpen)
		var actions []*auditdomain.AdminAction
		s := newTestService(repo, &actions)

		lists := map[string]func() error{
			"listUser": func() error { _, _, err := s.GetUserChats(ctx, "user-1", params); return err },
			"list":     func() error { _, _, err := s.GetChats(ctx, "", params); return err },
			"unread":   func() error { _, err := s.CountUnread(ctx, "user-1"); return err },
			"getOpen":  func() error { _, err := s.GetOpenChat(ctx, "user-1"); return err },
		}

		for step, list := range lists {
			Convey("When calling "+step, func() {
				So(list(), ShouldBeNil)
				repo.errs = map[string]error{step: testutil.ErrDBUnexpected}
				So(errors.Is(list(), testutil.ErrDBUnexpected), ShouldBeTrue)
			})
		}

		Convey("When the user has no open chat, there is no error and no chat", func() {
			repo.errs["getOpen"] = supportdomain.ErrChatNotFound
			chat, err := s.GetOpenChat(ctx, "user-1")
			So(err, ShouldBeNil)
			So(chat, ShouldBeNil)
		})
	})
}

func TestClose(t *testing.T) {
	ctx := context.Background()

	Convey("Given Close", t, func() {
		repo := newTestRepo(supportdomain.ChatOpen)
		var actions []*auditdomain.AdminAction
		s := newTestService(repo, &actions)

		Convey("When the chat is open, it is closed and audited", func() {
			So(s.Close(ctx, "chat-1", "admin-1"), ShouldBeNil)
			So(actions, ShouldHaveLength, 1)
			So(*actions[0], ShouldResemble, auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionCloseSupportChat,
				TargetType: auditdomain.TargetSupportChat, TargetID: "chat-1"})
		})

		Convey("When the chat is already closed", func() {
			repo.chat.Status = supportdomain.ChatClosed
			So(errors.Is(s.Close(ctx, "chat-1", "admin-1"), supportdomain.ErrChatClosed), ShouldBeTrue)
			So(actions, ShouldBeEmpty)
		})

		Convey("When a step fails", func() {
			for _, step := range []string{"lock", "close"} {
				repo.errs = map[string]error{step: testutil.ErrDBUnexpected}
				So(errors.Is(s.Close(ctx, "chat-1", "admin-1"), testutil.ErrDBUnexpected), ShouldBeTrue)
			}
			So(actions, ShouldBeEmpty)
		})
	})
}

func TestReopen(t *testing.T) {
	ctx := context.Background()

	Convey("Given a closed chat of user-1", t, func() {
		repo := newTestRepo(supportdomain.ChatClosed)
		closedAt := testNow.Add(-supportdomain.DefaultReopenWindow)
		repo.chat.ClosedAt = &closedAt
		var actions []*auditdomain.AdminAction
		s := newTestService(repo, &actions)

		Convey("When the owner reopens it on the last moment of the window, nothing is audited", func() {
			So(s.Reopen(ctx, "chat-1", owner), ShouldBeNil)
			So(repo.calls, ShouldResemble, []string{"lock", "reopen"})
			So(actions, ShouldBeEmpty)
		})

		Convey("When the window has passed, only the staff can reopen", func() {
			closedAt = closedAt.Add(-time.Second)
			So(errors.Is(s.Reopen(ctx, "chat-1", owner), supportdomain.ErrReopenExpired), ShouldBeTrue)
			So(s.Reopen(ctx, "chat-1", staff), ShouldBeNil)
			So(actions, ShouldHaveLength, 1)
			So(actions[0].ActionType, ShouldEqual, auditdomain.ActionReopenSupportChat)
		})

		Convey("When the closing time is unknown, the user cannot reopen", func() {
			repo.chat.ClosedAt = nil
			So(errors.Is(s.Reopen(ctx, "chat-1", owner), supportdomain.ErrReopenExpired), ShouldBeTrue)
		})

		Convey("When a stranger tries", func() {
			So(errors.Is(s.Reopen(ctx, "chat-1", stranger), supportdomain.ErrChatNotFound), ShouldBeTrue)
		})

		Convey("When the chat is open", func() {
			repo.chat.Status = supportdomain.ChatOpen
			So(errors.Is(s.Reopen(ctx, "chat-1", staff), supportdomain.ErrChatAlreadyOpen), ShouldBeTrue)
		})

		Convey("When a step fails", func() {
			for _, step := range []string{"lock", "reopen"} {
				repo.errs = map[string]error{step: testutil.ErrDBUnexpected}
				So(errors.Is(s.Reopen(ctx, "chat-1", staff), testutil.ErrDBUnexpected), ShouldBeTrue)
			}
		})
	})
}

func TestMessagesAfterPaging(t *testing.T) {
	Convey("Given a reconnected client", t, func() {
		repo := newTestRepo(supportdomain.ChatOpen)
		var actions []*auditdomain.AdminAction
		s := newTestService(repo, &actions)

		for following, want := range map[int]bool{supportdomain.MaxMessagesAfter: false, supportdomain.MaxMessagesAfter + 30: true} {
			repo.following = following
			list, hasMore, err := s.GetMessagesAfter(context.Background(), "chat-1", "22222222-2222-4222-8222-222222222222", supportdomain.Actor{ID: "user-1"})

			So(err, ShouldBeNil)
			So(list, ShouldHaveLength, supportdomain.MaxMessagesAfter)
			So(hasMore, ShouldEqual, want)
		}
	})
}

func TestMarkReadStaffNotifications(t *testing.T) {
	ctx := context.Background()
	const upTo = "22222222-2222-4222-8222-222222222222"
	staff := supportdomain.Actor{ID: "admin-1", Staff: true}

	Convey("Given a chat with unread messages", t, func() {
		repo := newTestRepo(supportdomain.ChatOpen)
		var actions []*auditdomain.AdminAction
		s := newTestService(repo, &actions)
		mark := func(actor supportdomain.Actor) error {
			_, err := s.MarkRead(ctx, "chat-1", upTo, actor)
			return err
		}

		Convey("The staff reading clears their notifications under the chat lock", func() {
			So(mark(staff), ShouldBeNil)
			So(repo.calls, ShouldResemble, []string{"get", "lock", "read", "readNotes"})
		})

		Convey("The user reading leaves the notifications alone", func() {
			So(mark(supportdomain.Actor{ID: "user-1"}), ShouldBeNil)
			So(repo.calls, ShouldResemble, []string{"get", "read"})
		})

		Convey("Nothing newly read clears nothing", func() {
			repo.marked = 0
			So(mark(staff), ShouldBeNil)
			So(repo.calls, ShouldResemble, []string{"get", "lock", "read"})
		})

		Convey("A failure of the lock or of the clearing is reported", func() {
			for _, step := range []string{"lock", "readNotes"} {
				repo.errs = map[string]error{step: testutil.ErrDBUnexpected}
				So(errors.Is(mark(staff), testutil.ErrDBUnexpected), ShouldBeTrue)
			}
		})
	})
}
