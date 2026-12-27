package worker

import (
	"context"
	"fmt"
	"testing"
	"time"

	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

func TestSupportUnreadWorker(t *testing.T) {
	Convey("Given the unread support worker", t, func() {
		var sides []events.EventType
		var failing events.EventType
		runner := &testutil.MockQueryRunner{ExecFn: func(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
			side, ok := args[2].(events.EventType)
			So(ok, ShouldBeTrue)
			So(args[0], ShouldEqual, supportUnreadAfter.Seconds())
			sides = append(sides, side)
			if side == failing {
				return pgconn.CommandTag{}, testutil.ErrDBUnexpected
			}
			return pgconn.CommandTag{}, nil
		}}

		Convey("It queues both sides", func() {
			So(queueSupportUnread(context.Background(), runner), ShouldBeNil)
			So(sides, ShouldResemble, []events.EventType{events.EventSupportMessageUnread, events.EventSupportReplyUnread})
		})

		Convey("A failure of one side is reported and the other still runs", func() {
			failing = events.EventSupportMessageUnread
			So(queueSupportUnread(context.Background(), runner), ShouldWrap, testutil.ErrDBUnexpected)
			So(sides, ShouldHaveLength, 2)
		})

		Convey("Two failures are both reported", func() {
			runner.ExecFn = func(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
				return pgconn.CommandTag{}, fmt.Errorf("%v: %w", args[2], testutil.ErrDBUnexpected)
			}
			err := queueSupportUnread(context.Background(), runner)
			So(err.Error(), ShouldContainSubstring, string(events.EventSupportMessageUnread))
			So(err.Error(), ShouldContainSubstring, string(events.EventSupportReplyUnread))
		})

		Convey("It is a named scheduled worker", func() {
			So(NewSupportUnreadWorker(runner, testutil.NewTestLogger(), time.Minute).metricName(), ShouldEqual, nameSupportUnread)
		})
	})
}

func TestSupportUnreadEmails(t *testing.T) {
	Convey("Given the support email workers", t, func() {
		message := NewSupportMessageUnreadEmail(EmailDeps{})
		reply := NewSupportReplyUnreadEmail(EmailDeps{})
		preferences := &notificationPreferences{EmailOnSupportMessage: true}

		Convey("Each honours its own preference", func() {
			So(message.cfg.PrefField(preferences), ShouldBeTrue)
			So(reply.cfg.PrefField(preferences), ShouldBeFalse)
		})

		Convey("The payload fills the template and names the recipient", func() {
			payload := events.SupportUnreadPayload{RecipientID: "u", ChatID: "c", MessageID: "m", Name: "Anna", Email: "a@b.c", Count: 2}
			sent := map[string]string{}
			for _, f := range reply.cfg.SchemaFields {
				sent[f.Name] = f.Value(payload, "https://learnflow.test")
			}
			So(sent, ShouldResemble, map[string]string{"name": "Anna", "count": "2", "chatUrl": "https://learnflow.test/support/chats/c"})
			So(message.cfg.SchemaFields[2].Value(payload, ""), ShouldEqual, "/admin/support/chats/c")
			So(reply.cfg.RecipientID(payload), ShouldEqual, "u")
			So(ValidatePayload(reply.cfg.Name, payload), ShouldBeNil)
			So(payload.GetIdempotencyKey(), ShouldResemble, []string{"c", "m", "u"})
			So(payload.NotificationData(), ShouldResemble, map[string]any{"chat_id": "c", "message_id": "m"})
			So(ValidatePayload(reply.cfg.Name, events.SupportUnreadPayload{}), ShouldNotBeNil)
		})
	})
}
