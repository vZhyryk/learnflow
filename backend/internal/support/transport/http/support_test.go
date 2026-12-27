package supporthttp_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"learnflow_backend/internal/shared/testutil"
	supportdomain "learnflow_backend/internal/support/domain"

	. "github.com/smartystreets/goconvey/convey"
)

const (
	chatID    = "22222222-2222-2222-2222-222222222222"
	userBase  = "/api/v1/support"
	adminBase = "/api/v1/admin/support/chats"
)

func request(method, path, body string) *http.Request {
	return testutil.WithUser(httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body)))
}

var routes = []struct {
	method, path, body, call, key string
	actor                         supportdomain.Actor
}{
	{http.MethodGet, userBase + "/chat", "", "open", `"chat"`, supportdomain.Actor{ID: "user-123"}},
	{http.MethodGet, userBase + "/chat/unread", "", "unread", `"unread_count"`, supportdomain.Actor{ID: "user-123"}},
	{http.MethodGet, userBase + "/chats", "", "userChats", `"chats"`, supportdomain.Actor{ID: "user-123"}},
	{http.MethodGet, userBase + "/chats/" + chatID + "/messages", "", "messages", `"messages"`, supportdomain.Actor{ID: "user-123"}},
	{http.MethodGet, userBase + "/chats/" + chatID + "/messages?after=m1", "", "after", `"has_more"`, supportdomain.Actor{ID: "user-123"}},
	{http.MethodPost, userBase + "/chats/" + chatID + "/reopen", "", "reopen", `"status"`, supportdomain.Actor{ID: "user-123"}},
	{http.MethodGet, adminBase, "", "chats", `"chats"`, supportdomain.Actor{}},
	{http.MethodGet, adminBase + "/" + chatID, "", "chat", `"chat"`, supportdomain.Actor{}},
	{http.MethodGet, adminBase + "/" + chatID + "/messages", "", "messages", `"messages"`, supportdomain.Actor{ID: "user-123", Staff: true}},
	{http.MethodGet, adminBase + "/" + chatID + "/messages?after=m1", "", "after", `"has_more"`, supportdomain.Actor{ID: "user-123", Staff: true}},
	{http.MethodPut, adminBase + "/" + chatID + "/status", `{"status":"closed"}`, "close", `"status"`, supportdomain.Actor{ID: "user-123"}},
	{http.MethodPut, adminBase + "/" + chatID + "/status", `{"status":"open"}`, "reopen", `"status"`, supportdomain.Actor{ID: "user-123", Staff: true}},
}

func TestSupportRoutes(t *testing.T) {
	Convey("Given the support routes", t, func() {
		for _, route := range routes {
			Convey("When calling "+route.method+" "+route.path+" "+route.body, func() {
				svc := &mockService{}
				mux := newMux(svc)

				w := testutil.ServeHTTP(mux, request(route.method, route.path, route.body))
				So(w.Code, ShouldEqual, http.StatusOK)
				So(w.Body.String(), ShouldContainSubstring, route.key+":")
				So(svc.call, ShouldEqual, route.call)
				if strings.Contains(route.path, chatID) {
					So(svc.chatID, ShouldEqual, chatID)
				}
				if route.call == "after" {
					So(svc.after, ShouldEqual, "m1")
				}
				So(svc.actor, ShouldResemble, route.actor)

				svc.err = testutil.ErrDBUnexpected
				So(testutil.ServeHTTP(mux, request(route.method, route.path, route.body)).Code, ShouldEqual, http.StatusInternalServerError)

				So(func() { mux.ServeHTTP(&testutil.ErrWriter{}, request(route.method, route.path, route.body)) }, ShouldNotPanic)
			})
		}
	})
}

func TestSupportErrorStatuses(t *testing.T) {
	Convey("Given a service error", t, func() {
		for err, code := range map[error]int{
			supportdomain.ErrChatNotFound:     http.StatusNotFound,
			supportdomain.ErrInvalidMessageID: http.StatusBadRequest,
			supportdomain.ErrChatClosed:       http.StatusConflict,
			supportdomain.ErrChatAlreadyOpen:  http.StatusConflict,
			supportdomain.ErrOpenChatExists:   http.StatusConflict,
			supportdomain.ErrReopenExpired:    http.StatusConflict,
		} {
			Convey("When it is "+err.Error(), func() {
				mux := newMux(&mockService{err: err})
				w := testutil.ServeHTTP(mux, request(http.MethodPost, userBase+"/chats/"+chatID+"/reopen", ""))
				So(w.Code, ShouldEqual, code)
			})
		}
	})
}

func TestSupportBadInput(t *testing.T) {
	Convey("Given malformed input", t, func() {
		svc := &mockService{}
		mux := newMux(svc)
		status := func(method, path, body string) int {
			return testutil.ServeHTTP(mux, request(method, path, body)).Code
		}

		Convey("When the chat id is not a UUID, every chat route is a 404", func() {
			So(status(http.MethodGet, userBase+"/chats/x/messages", ""), ShouldEqual, http.StatusNotFound)
			So(status(http.MethodPost, userBase+"/chats/x/reopen", ""), ShouldEqual, http.StatusNotFound)
			So(status(http.MethodGet, adminBase+"/x/messages", ""), ShouldEqual, http.StatusNotFound)
			So(status(http.MethodPut, adminBase+"/x/status", `{"status":"open"}`), ShouldEqual, http.StatusNotFound)
			So(svc.call, ShouldBeEmpty)
		})

		Convey("When the status is unknown or the body is not JSON", func() {
			So(status(http.MethodGet, adminBase+"?status=lost", ""), ShouldEqual, http.StatusBadRequest)
			So(status(http.MethodPut, adminBase+"/"+chatID+"/status", `{"status":"lost"}`), ShouldEqual, http.StatusBadRequest)
			So(status(http.MethodPut, adminBase+"/"+chatID+"/status", "{"), ShouldEqual, http.StatusBadRequest)
			So(svc.call, ShouldBeEmpty)
		})

		Convey("When a status filter is given, it reaches the service", func() {
			So(status(http.MethodGet, adminBase+"?status=closed", ""), ShouldEqual, http.StatusOK)
			So(svc.status, ShouldEqual, supportdomain.ChatClosed)
		})

		Convey("When there is no user in the context, it panics (middleware invariant violated)", func() {
			r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, userBase+"/chat", http.NoBody)
			So(func() { testutil.ServeHTTP(mux, r) }, ShouldPanic)
		})
	})
}
