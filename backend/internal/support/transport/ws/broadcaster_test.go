package supportws_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"learnflow_backend/internal/infrastructure/ws"
	"learnflow_backend/internal/shared/testutil"
	supportdomain "learnflow_backend/internal/support/domain"
	supportws "learnflow_backend/internal/support/transport/ws"

	"github.com/coder/websocket/wsjson"
	"github.com/justinas/alice"
	. "github.com/smartystreets/goconvey/convey"
)

func TestBroadcasterReachesTheOtherSide(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	Convey("Given a user and a staff socket on one hub", t, func() {
		hub := ws.NewHub()
		mux := http.NewServeMux()
		supportws.NewHandler(&mockService{}, hub, testutil.NewTestLogger()).RegisterRoutes(mux, alice.New(session), alice.New(session))
		server := serveMux(t, mux)
		user := connect(ctx, t, server, "/api/v1/support/ws")
		staff := connect(ctx, t, server, "/api/v1/admin/support/ws")
		// A reply proves that the connection is registered.
		So(exchange(ctx, t, user, "message", `{"body":"x"}`).Type, ShouldEqual, "message")
		So(exchange(ctx, t, staff, "message", `{"body":"x","chat_id":"`+chatID+`"}`).Type, ShouldEqual, "message")

		Convey("Each kind of event arrives with its data on both sides", func() {
			broadcaster := supportws.NewBroadcaster(hub)
			for _, event := range []supportdomain.Event{
				{Type: supportdomain.EventMessage, Message: &supportdomain.Message{ID: msgID}},
				{Type: supportdomain.EventRead, Read: &supportdomain.ReadReceipt{ChatID: chatID}},
				{Type: supportdomain.EventStatus, Status: &supportdomain.StatusChange{ChatID: chatID, Status: supportdomain.ChatClosed}},
			} {
				event.ChatUserID = userID
				broadcaster.Broadcast(ctx, event)

				var toUser, toStaff ws.ServerMessage
				So(wsjson.Read(ctx, user, &toUser), ShouldBeNil)
				So(wsjson.Read(ctx, staff, &toStaff), ShouldBeNil)
				So(toUser.Type, ShouldEqual, string(event.Type))
				So(toUser.Data, ShouldNotBeNil)
				So(toStaff, ShouldResemble, toUser)
			}
		})
	})
}
