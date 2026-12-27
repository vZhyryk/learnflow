package supportdomain

import (
	"errors"
	"strings"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
)

func TestNewMessageValidate(t *testing.T) {
	Convey("Given a new message", t, func() {
		for _, tc := range []struct {
			name, body, replyTo string
			want                error
		}{
			{"plain text", "hello", "", nil},
			{"the longest body, counted in characters", strings.Repeat("ї", MaxBodyLength), "", nil},
			{"a quoted message", "yes", "3f1b6a52-7a0e-4f55-9d55-0d7a3a1f2b10", nil},
			{"only spaces", " \n ", "", ErrEmptyMessage},
			{"a NUL byte, which Postgres rejects", "a\x00b", "", ErrEmptyMessage},
			{"a too long body", strings.Repeat("a", MaxBodyLength+1), "", ErrMessageTooLong},
			{"a quoted id that is not a UUID", "yes", "m1", ErrInvalidReply},
		} {
			Convey("When it is "+tc.name, func() {
				msg := NewMessage{Body: tc.body, ReplyToMessageID: tc.replyTo}
				So(errors.Is(msg.Validate(), tc.want), ShouldBeTrue)
			})
		}

		Convey("When it has surrounding spaces, they are trimmed", func() {
			msg := NewMessage{Body: "  hi \n"}
			So(msg.Validate(), ShouldBeNil)
			So(msg.Body, ShouldEqual, "hi")
		})
	})
}

func TestChatVisibleTo(t *testing.T) {
	Convey("Given a chat of user-1", t, func() {
		chat := &Chat{UserID: "user-1"}

		So(chat.VisibleTo(Actor{ID: "user-1"}), ShouldBeTrue)
		So(chat.VisibleTo(Actor{ID: "user-2"}), ShouldBeFalse)
		So(chat.VisibleTo(Actor{ID: "admin-1", Staff: true}), ShouldBeTrue)
	})
}

func TestNewMessageClientID(t *testing.T) {
	Convey("Given a message with a client id", t, func() {
		msg := NewMessage{Body: "hi", ClientID: "33333333-3333-4333-8333-333333333333"}
		So(msg.Validate(), ShouldBeNil)

		msg.ClientID = "not-a-uuid"
		So(errors.Is(msg.Validate(), ErrInvalidClientID), ShouldBeTrue)
	})
}
