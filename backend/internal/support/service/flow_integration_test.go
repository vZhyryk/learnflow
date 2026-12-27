//go:build integration

package supportservice

import (
	"context"
	"errors"
	"sync"
	"testing"

	auditrepository "learnflow_backend/internal/audit/repository"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"
	supportdomain "learnflow_backend/internal/support/domain"
	supportrepository "learnflow_backend/internal/support/repository"

	"github.com/jackc/pgx/v5/pgxpool"
	. "github.com/smartystreets/goconvey/convey"
)

// newIntegrationService commits real transactions, so every test uses its own users and removes their rows.
func newIntegrationService(t *testing.T) (*Service, *pgxpool.Pool, func() string) {
	t.Helper()
	pool := testutil.NewTestPool(t)
	s := New(supportrepository.NewRepository(pool), auditrepository.New(pool), db.NewTransactor(pool), &mockBroadcaster{}, 0)

	newUser := func() string {
		id := testutil.InsertRandomTestUser(t, pool)
		t.Cleanup(func() { testutil.DeleteSupportChats(t, pool, id) })
		return id
	}
	return s, pool, newUser
}

func TestParallelFirstMessages_Integration(t *testing.T) {
	ctx := context.Background()
	s, pool, newUser := newIntegrationService(t)

	Convey("Given a user without a chat", t, func() {
		userID := newUser()

		Convey("When many first messages arrive at once, they land in one chat", func() {
			var wg sync.WaitGroup
			errs := make([]error, 5)
			for i := range errs {
				wg.Add(1)
				go func() {
					defer wg.Done()
					_, errs[i] = s.SendUserMessage(ctx, userID, supportdomain.NewMessage{Body: "hello"})
				}()
			}
			wg.Wait()

			for _, err := range errs {
				So(err, ShouldBeNil)
			}
			So(testutil.CountRows(t, pool, `SELECT COUNT(*) FROM support_chats WHERE user_id = $1`, userID), ShouldEqual, 1)
		})
	})
}

func TestConversation_Integration(t *testing.T) {
	ctx := context.Background()
	s, pool, newUser := newIntegrationService(t)
	params := pagination.NewParams(1, 20)

	Convey("Given a user and an admin", t, func() {
		userID, adminID := newUser(), newUser()
		_, err := pool.Exec(ctx, `UPDATE users SET role = 'admin' WHERE id = $1`, adminID)
		So(err, ShouldBeNil)
		user, admin := supportdomain.Actor{ID: userID}, supportdomain.Actor{ID: adminID, Staff: true}

		question, err := s.SendUserMessage(ctx, userID, supportdomain.NewMessage{Body: "the course does not open"})
		So(err, ShouldBeNil)
		answer, err := s.SendStaffMessage(ctx, question.ChatID, adminID,
			supportdomain.NewMessage{Body: "reload the page", ReplyToMessageID: question.ID})
		So(err, ShouldBeNil)

		Convey("Then the admin is notified, the quote is returned and unread is counted per side", func() {
			So(testutil.CountRows(t, pool, `SELECT COUNT(*) FROM notifications
				WHERE user_id = $1 AND kind = 'support_message_admin' AND payload_json->>'message_id' = $2`, adminID, question.ID), ShouldEqual, 1)
			So(*answer.ReplyToBody, ShouldEqual, question.Body)
			So(answer.FromStaff, ShouldBeTrue)

			after, hasMore, err := s.GetMessagesAfter(ctx, question.ChatID, question.ID, user)
			So(err, ShouldBeNil)
			So(after, ShouldHaveLength, 1)
			So(after[0].ID, ShouldEqual, answer.ID)
			So(hasMore, ShouldBeFalse)

			unread, err := s.CountUnread(ctx, userID)
			So(err, ShouldBeNil)
			So(unread, ShouldEqual, 1)

			changed, err := s.MarkRead(ctx, question.ChatID, answer.ID, user)
			So(err, ShouldBeNil)
			So(changed, ShouldEqual, 1)

			chats, _, err := s.GetUserChats(ctx, userID, params)
			So(err, ShouldBeNil)
			So(chats[0].UnreadCount, ShouldEqual, 0)

			So(listed(ctx, s, supportdomain.ChatOpen), ShouldContain, question.ChatID)
			So(listed(ctx, s, supportdomain.ChatClosed), ShouldNotContain, question.ChatID)

			page, total, err := s.GetMessages(ctx, question.ChatID, admin, params)
			So(err, ShouldBeNil)
			So(total, ShouldEqual, 2)
			So(page[0].ID, ShouldEqual, answer.ID)
		})

		Convey("Then a message of another chat cannot be quoted", func() {
			other, err := s.SendUserMessage(ctx, newUser(), supportdomain.NewMessage{Body: "private"})
			So(err, ShouldBeNil)

			_, err = s.SendUserMessage(ctx, userID, supportdomain.NewMessage{Body: "hm", ReplyToMessageID: other.ID})
			So(errors.Is(err, supportdomain.ErrInvalidReply), ShouldBeTrue)
		})

		Convey("Then after closing, a new message opens a new chat and the old one cannot be reopened meanwhile", func() {
			So(s.Close(ctx, question.ChatID, adminID), ShouldBeNil)
			So(s.Reopen(ctx, question.ChatID, user), ShouldBeNil)
			So(s.Close(ctx, question.ChatID, adminID), ShouldBeNil)

			next, err := s.SendUserMessage(ctx, userID, supportdomain.NewMessage{Body: "another question"})
			So(err, ShouldBeNil)
			So(next.ChatID, ShouldNotEqual, question.ChatID)
			So(errors.Is(s.Reopen(ctx, question.ChatID, user), supportdomain.ErrOpenChatExists), ShouldBeTrue)
			So(testutil.CountRows(t, pool, `SELECT COUNT(*) FROM admin_actions WHERE target_id = $1`, question.ChatID), ShouldEqual, 2)
		})
	})
}

func TestMarkReadUpTo_Integration(t *testing.T) {
	ctx := context.Background()
	s, _, newUser := newIntegrationService(t)

	Convey("Given two unread support replies", t, func() {
		userID, adminID := newUser(), newUser()
		question, err := s.SendUserMessage(ctx, userID, supportdomain.NewMessage{Body: "help"})
		So(err, ShouldBeNil)
		first, err := s.SendStaffMessage(ctx, question.ChatID, adminID, supportdomain.NewMessage{Body: "reload"})
		So(err, ShouldBeNil)
		_, err = s.SendStaffMessage(ctx, question.ChatID, adminID, supportdomain.NewMessage{Body: "did it help?"})
		So(err, ShouldBeNil)

		Convey("Reading up to the first leaves the later one unread", func() {
			changed, err := s.MarkRead(ctx, question.ChatID, first.ID, supportdomain.Actor{ID: userID})
			So(err, ShouldBeNil)
			So(changed, ShouldEqual, 1)

			unread, err := s.CountUnread(ctx, userID)
			So(err, ShouldBeNil)
			So(unread, ShouldEqual, 1)
		})
	})
}

// listed returns the ids of the newest chats with the status; the database is shared with other tests.
func listed(ctx context.Context, s *Service, status supportdomain.ChatStatus) []string {
	chats, _, err := s.GetChats(ctx, status, pagination.NewParams(1, 100))
	So(err, ShouldBeNil)
	ids := make([]string, len(chats))
	for i, chat := range chats {
		ids[i] = chat.ID
	}
	return ids
}

func TestStaffNotifications_Integration(t *testing.T) {
	ctx := context.Background()
	s, pool, newUser := newIntegrationService(t)

	Convey("Given an admin and a user who has written twice", t, func() {
		userID, adminID := newUser(), newUser()
		_, err := pool.Exec(ctx, `UPDATE users SET role = 'admin' WHERE id = $1`, adminID)
		So(err, ShouldBeNil)
		first, err := s.SendUserMessage(ctx, userID, supportdomain.NewMessage{Body: "help"})
		So(err, ShouldBeNil)
		second, err := s.SendUserMessage(ctx, userID, supportdomain.NewMessage{Body: "anyone?"})
		So(err, ShouldBeNil)

		admin := supportdomain.Actor{ID: adminID, Staff: true}
		unread := func() int {
			return testutil.CountRows(t, pool, `SELECT COUNT(*) FROM notifications
				WHERE user_id = $1 AND read_at IS NULL AND payload_json->>'chat_id' = $2`, adminID, first.ChatID)
		}

		Convey("There is one notification until all of it is read, then a new message makes a new one", func() {
			So(unread(), ShouldEqual, 1)

			_, err := s.MarkRead(ctx, first.ChatID, first.ID, admin)
			So(err, ShouldBeNil)
			So(unread(), ShouldEqual, 1)

			_, err = s.MarkRead(ctx, first.ChatID, second.ID, admin)
			So(err, ShouldBeNil)
			So(unread(), ShouldEqual, 0)

			_, err = s.SendUserMessage(ctx, userID, supportdomain.NewMessage{Body: "one more"})
			So(err, ShouldBeNil)
			So(unread(), ShouldEqual, 1)
		})

		Convey("A blocked user's chat leaves the queue but stays in the full list", func() {
			_, err := pool.Exec(ctx, `UPDATE users SET status = 'blocked' WHERE id = $1`, userID)
			So(err, ShouldBeNil)

			So(listed(ctx, s, supportdomain.ChatOpen), ShouldNotContain, first.ChatID)
			_, total, err := s.GetChats(ctx, "", pagination.NewParams(1, 100))
			So(err, ShouldBeNil)
			So(total, ShouldBeGreaterThan, 0)
		})
	})
}

func TestResendAndReply_Integration(t *testing.T) {
	ctx := context.Background()
	s, pool, newUser := newIntegrationService(t)

	Convey("Given a message sent with a client id", t, func() {
		userID := newUser()
		msg := supportdomain.NewMessage{Body: "help", ClientID: "44444444-4444-4444-8444-444444444444"}
		first, err := s.SendUserMessage(ctx, userID, msg)
		So(err, ShouldBeNil)

		Convey("Sending it again, even in parallel, stores one message", func() {
			var wg sync.WaitGroup
			ids := make([]string, 5)
			for i := range ids {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if sent, err := s.SendUserMessage(ctx, userID, msg); err == nil {
						ids[i] = sent.ID
					}
				}()
			}
			wg.Wait()

			for _, id := range ids {
				So(id, ShouldEqual, first.ID)
			}
			So(testutil.CountRows(t, pool, `SELECT COUNT(*) FROM support_messages WHERE chat_id = $1`, first.ChatID), ShouldEqual, 1)
		})
	})
}

func TestReplyNotification_Integration(t *testing.T) {
	ctx := context.Background()
	s, pool, newUser := newIntegrationService(t)

	Convey("Given two staff replies to a question", t, func() {
		userID, adminID := newUser(), newUser()
		user := supportdomain.Actor{ID: userID}
		question, err := s.SendUserMessage(ctx, userID, supportdomain.NewMessage{Body: "help"})
		So(err, ShouldBeNil)
		reply, err := s.SendStaffMessage(ctx, question.ChatID, adminID, supportdomain.NewMessage{Body: "reload", ReplyToMessageID: question.ID})
		So(err, ShouldBeNil)
		last, err := s.SendStaffMessage(ctx, question.ChatID, adminID, supportdomain.NewMessage{Body: "and?"})
		So(err, ShouldBeNil)
		unread := func() int {
			return testutil.CountRows(t, pool, `SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND kind = 'support_reply' AND read_at IS NULL`, userID)
		}

		Convey("The user has one notification until they read the chat", func() {
			So(unread(), ShouldEqual, 1)

			_, err := s.MarkRead(ctx, question.ChatID, last.ID, user)
			So(err, ShouldBeNil)
			So(unread(), ShouldEqual, 0)
		})

		Convey("The quote names its side and the chat can be loaded alone", func() {
			So(*reply.ReplyToFromStaff, ShouldBeFalse)

			chat, err := s.GetChat(ctx, question.ChatID)
			So(err, ShouldBeNil)
			So(chat.UserID, ShouldEqual, userID)

			_, _, err = s.GetMessagesAfter(ctx, question.ChatID, "55555555-5555-4555-8555-555555555555", user)
			So(errors.Is(err, supportdomain.ErrInvalidMessageID), ShouldBeTrue)
		})
	})
}
