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

	"github.com/jackc/pgx/v5"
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
		t.Cleanup(func() {
			deleteChatAudit(t, pool, id)
			for _, query := range []string{
				`DELETE FROM notifications WHERE payload_json->>'chat_id' IN (SELECT id::text FROM support_chats WHERE user_id = $1)`,
				`UPDATE support_messages SET reply_to_message_id = NULL WHERE chat_id IN (SELECT id FROM support_chats WHERE user_id = $1)`,
				`DELETE FROM support_messages WHERE chat_id IN (SELECT id FROM support_chats WHERE user_id = $1)`,
				`DELETE FROM support_chats WHERE user_id = $1`,
			} {
				if _, err := pool.Exec(context.Background(), query, id); err != nil {
					t.Errorf("cleanup: %v", err)
				}
			}
		})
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

			after, err := s.GetMessagesAfter(ctx, question.ChatID, question.ID, user)
			So(err, ShouldBeNil)
			So(after, ShouldHaveLength, 1)
			So(after[0].ID, ShouldEqual, answer.ID)

			unread, err := s.CountUnread(ctx, userID)
			So(err, ShouldBeNil)
			So(unread, ShouldEqual, 1)

			changed, err := s.MarkRead(ctx, question.ChatID, answer.ID, user)
			So(err, ShouldBeNil)
			So(changed, ShouldEqual, 1)

			chats, _, err := s.GetUserChats(ctx, userID, params)
			So(err, ShouldBeNil)
			So(chats[0].UnreadCount, ShouldEqual, 0)

			all, _, err := s.GetChats(ctx, supportdomain.ChatOpen, params)
			So(err, ShouldBeNil)
			So(all, ShouldNotBeEmpty)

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

// deleteChatAudit removes the user's audit rows through testutil, since admin_actions rejects a plain DELETE.
func deleteChatAudit(t *testing.T, pool *pgxpool.Pool, userID string) {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT id::text FROM support_chats WHERE user_id = $1`, userID)
	if err != nil {
		t.Errorf("cleanup: %v", err)
		return
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Errorf("cleanup: %v", err)
		return
	}
	for _, id := range ids {
		testutil.DeleteAdminActionsByTarget(t, pool, id)
	}
}
