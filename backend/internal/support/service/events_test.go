package supportservice

import (
	"context"
	"testing"
	"time"

	auditdomain "learnflow_backend/internal/audit/domain"
	"learnflow_backend/internal/shared/testutil"
	supportdomain "learnflow_backend/internal/support/domain"

	. "github.com/smartystreets/goconvey/convey"
)

func broadcasting(repo *mockRepo) (*Service, *mockBroadcaster) {
	var actions []*auditdomain.AdminAction
	sent := &mockBroadcaster{}
	s := newTestService(repo, &actions)
	s.broadcaster = sent

	return s, sent
}

func TestBroadcastEvents(t *testing.T) {
	ctx := context.Background()
	const upTo = "33333333-3333-4333-8333-333333333333"
	body := supportdomain.NewMessage{Body: "hi"}

	Convey("Given an open chat of user-1", t, func() {
		repo := newTestRepo(supportdomain.ChatOpen)
		s, sent := broadcasting(repo)

		Convey("Messages, reads and closing are broadcast for its owner", func() {
			_, err := s.SendUserMessage(ctx, "user-1", body)
			So(err, ShouldBeNil)
			_, err = s.SendStaffMessage(ctx, "chat-1", "admin-1", body)
			So(err, ShouldBeNil)
			_, err = s.MarkRead(ctx, "chat-1", upTo, supportdomain.Actor{ID: "user-1"})
			So(err, ShouldBeNil)
			So(s.Close(ctx, "chat-1", "admin-1"), ShouldBeNil)

			kinds := make([]supportdomain.EventType, 0, len(sent.events))
			for _, event := range sent.events {
				So(event.ChatUserID, ShouldEqual, "user-1")
				kinds = append(kinds, event.Type)
			}
			So(kinds, ShouldResemble, []supportdomain.EventType{
				supportdomain.EventMessage, supportdomain.EventMessage, supportdomain.EventRead, supportdomain.EventStatus,
			})
			So(sent.events[0].Message.Body, ShouldEqual, "hi")
			So(sent.events[2].Read, ShouldResemble, &supportdomain.ReadReceipt{ChatID: "chat-1", UpTo: upTo, Count: 2})
			So(sent.events[3].Status, ShouldResemble, &supportdomain.StatusChange{ChatID: "chat-1", Status: supportdomain.ChatClosed})
		})

		Convey("A failed write broadcasts nothing", func() {
			repo.errs["create"] = testutil.ErrDBUnexpected
			repo.errs["close"] = testutil.ErrDBUnexpected
			_, err := s.SendUserMessage(ctx, "user-1", body)
			So(err, ShouldNotBeNil)
			So(s.Close(ctx, "chat-1", "admin-1"), ShouldNotBeNil)
			So(sent.events, ShouldBeEmpty)
		})
	})

	Convey("Given a closed chat, reopening broadcasts the new status", t, func() {
		s, sent := broadcasting(newTestRepo(supportdomain.ChatClosed))

		So(s.Reopen(ctx, "chat-1", supportdomain.Actor{ID: "admin-1", Staff: true}), ShouldBeNil)
		So(sent.events, ShouldHaveLength, 1)
		So(sent.events[0].Status.Status, ShouldEqual, supportdomain.ChatOpen)
	})
}

func TestNoBroadcast(t *testing.T) {
	ctx := context.Background()
	const upTo = "33333333-3333-4333-8333-333333333333"
	body := supportdomain.NewMessage{Body: "hi"}

	Convey("Given a transaction that fails to commit, nothing is broadcast", t, func() {
		staff := supportdomain.Actor{ID: "admin-1", Staff: true}
		open, openSent := broadcasting(newTestRepo(supportdomain.ChatOpen))
		closed, closedSent := broadcasting(newTestRepo(supportdomain.ChatClosed))
		open.transactor, closed.transactor = failingCommit{}, failingCommit{}

		_, err := open.SendUserMessage(ctx, "user-1", body)
		So(err, ShouldWrap, testutil.ErrDBUnexpected)
		_, err = open.SendStaffMessage(ctx, "chat-1", "admin-1", body)
		So(err, ShouldWrap, testutil.ErrDBUnexpected)
		So(open.Close(ctx, "chat-1", "admin-1"), ShouldWrap, testutil.ErrDBUnexpected)
		So(closed.Reopen(ctx, "chat-1", staff), ShouldWrap, testutil.ErrDBUnexpected)
		So(openSent.events, ShouldBeEmpty)
		So(closedSent.events, ShouldBeEmpty)
	})

	Convey("Given an audit log that fails, closing and reopening fail and broadcast nothing", t, func() {
		var actions []*auditdomain.AdminAction
		failing := testutil.CapturingAdminActions(&actions, testutil.ErrDBUnexpected)
		open, openSent := broadcasting(newTestRepo(supportdomain.ChatOpen))
		closed, closedSent := broadcasting(newTestRepo(supportdomain.ChatClosed))
		open.audit, closed.audit = failing, failing

		So(open.Close(ctx, "chat-1", "admin-1"), ShouldWrap, testutil.ErrDBUnexpected)
		So(closed.Reopen(ctx, "chat-1", supportdomain.Actor{ID: "admin-1", Staff: true}), ShouldWrap, testutil.ErrDBUnexpected)
		So(openSent.events, ShouldBeEmpty)
		So(closedSent.events, ShouldBeEmpty)
	})

	Convey("Given nothing left to mark, reading broadcasts nothing", t, func() {
		repo := newTestRepo(supportdomain.ChatOpen)
		repo.marked = 0
		s, sent := broadcasting(repo)

		changed, err := s.MarkRead(ctx, "chat-1", upTo, supportdomain.Actor{ID: "user-1"})
		So(err, ShouldBeNil)
		So(changed, ShouldEqual, 0)
		So(sent.events, ShouldBeEmpty)
	})
}

func TestReopenWindowFromConfig(t *testing.T) {
	ctx := context.Background()

	Convey("Given a one hour reopen window", t, func() {
		repo := newTestRepo(supportdomain.ChatClosed)
		var actions []*auditdomain.AdminAction
		s := New(repo, testutil.CapturingAdminActions(&actions, nil), testutil.NoopTransactor{}, &mockBroadcaster{}, time.Hour)
		s.now = func() time.Time { return testNow }
		closedAgo := func(d time.Duration) {
			at := testNow.Add(-d)
			repo.chat.ClosedAt = &at
		}
		user := supportdomain.Actor{ID: "user-1"}

		closedAgo(2 * time.Hour)
		So(s.Reopen(ctx, "chat-1", user), ShouldWrap, supportdomain.ErrReopenExpired)
		closedAgo(30 * time.Minute)
		So(s.Reopen(ctx, "chat-1", user), ShouldBeNil)
	})
}
