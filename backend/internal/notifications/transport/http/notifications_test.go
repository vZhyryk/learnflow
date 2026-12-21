package notificationshttp_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	notificationsdomain "learnflow_backend/internal/notifications/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

const (
	listPath       = "/api/v1/notifications"
	markAllPath    = "/api/v1/notifications/read"
	notificationID = "22222222-2222-2222-2222-222222222222"
)

func request(method, path string) *http.Request {
	return testutil.WithUser(httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody))
}

// conveyRouteGuards registers the three scenarios every notifications route shares.
func conveyRouteGuards(mux *http.ServeMux, method, path string, failWith func(error)) {
	Convey("When there is no user in the context, it panics (middleware invariant violated)", func() {
		r := httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody)
		So(func() { testutil.ServeHTTP(mux, r) }, ShouldPanic)
	})

	Convey("When the service fails unexpectedly, the response is a 500", func() {
		failWith(testutil.ErrDBUnexpected)

		So(testutil.ServeHTTP(mux, request(method, path)).Code, ShouldEqual, http.StatusInternalServerError)
	})

	Convey("When the response write fails, it does not panic", func() {
		So(func() { mux.ServeHTTP(&testutil.ErrWriter{}, request(method, path)) }, ShouldNotPanic)
	})
}

type inboxFixture struct {
	mux           *http.ServeMux
	gotUserID     string
	gotParams     pagination.Params
	gotUnreadOnly bool
	svcErr        error
}

func newInboxFixture() *inboxFixture {
	f := &inboxFixture{}
	f.mux = newMux(&mockService{getInbox: func(_ context.Context, userID string, params pagination.Params, unreadOnly bool) (*notificationsdomain.Inbox, error) {
		f.gotUserID, f.gotParams, f.gotUnreadOnly = userID, params, unreadOnly
		if f.svcErr != nil {
			return nil, f.svcErr
		}
		return &notificationsdomain.Inbox{Notifications: []*notificationsdomain.Notification{{ID: "n-1", Kind: "reminder"}}, Total: 9, UnreadCount: 2}, nil
	}})

	return f
}

func TestGetInboxRoute(t *testing.T) {
	Convey("GET "+listPath, t, func() {
		f := newInboxFixture()

		conveyRouteGuards(f.mux, http.MethodGet, listPath, func(err error) { f.svcErr = err })

		Convey("The inbox of the session user is returned with total and unread_count", func() {
			w := testutil.ServeHTTP(f.mux, request(http.MethodGet, listPath))

			So(w.Code, ShouldEqual, http.StatusOK)
			body := testutil.DecodeBody(t, w.Body.Bytes())
			list, ok := body["notifications"].([]any)
			So(ok, ShouldBeTrue)
			So(list, ShouldHaveLength, 1)
			So(body["total"], ShouldEqual, 9)
			So(body["unread_count"], ShouldEqual, 2)
			So(f.gotUserID, ShouldEqual, "user-123")
		})

		Convey("page and page_size are passed to the service", func() {
			testutil.ServeHTTP(f.mux, request(http.MethodGet, listPath+"?page=3&page_size=10"))

			So(f.gotParams, ShouldResemble, pagination.NewParams(3, 10))
		})
	})
}

func TestGetInboxUnreadParam(t *testing.T) {
	Convey("GET "+listPath+"?unread=", t, func() {
		f := newInboxFixture()

		Convey("Without the parameter the whole inbox is requested", func() {
			testutil.ServeHTTP(f.mux, request(http.MethodGet, listPath))

			So(f.gotUnreadOnly, ShouldBeFalse)
		})

		Convey("unread=true asks the service for unread notifications only", func() {
			w := testutil.ServeHTTP(f.mux, request(http.MethodGet, listPath+"?unread=true"))

			So(w.Code, ShouldEqual, http.StatusOK)
			So(f.gotUnreadOnly, ShouldBeTrue)
		})

		Convey("unread=false is the same as no parameter", func() {
			testutil.ServeHTTP(f.mux, request(http.MethodGet, listPath+"?unread=false"))

			So(f.gotUnreadOnly, ShouldBeFalse)
		})

		Convey("A value that is not a boolean is a 400 and never reaches the service", func() {
			w := testutil.ServeHTTP(f.mux, request(http.MethodGet, listPath+"?unread=maybe"))

			So(w.Code, ShouldEqual, http.StatusBadRequest)
			So(f.gotUserID, ShouldBeEmpty)
		})

		Convey("Values a lenient parser would accept (1, TRUE) are a 400 too", func() {
			for _, value := range []string{"1", "TRUE", "t"} {
				w := testutil.ServeHTTP(f.mux, request(http.MethodGet, listPath+"?unread="+value))

				So(w.Code, ShouldEqual, http.StatusBadRequest)
			}
			So(f.gotUserID, ShouldBeEmpty)
		})

		Convey("A failing response write for the 400 does not panic", func() {
			So(func() { f.mux.ServeHTTP(&testutil.ErrWriter{}, request(http.MethodGet, listPath+"?unread=maybe")) }, ShouldNotPanic)
		})
	})
}

func TestMarkReadRoute(t *testing.T) {
	Convey("PATCH "+listPath+"/{id}/read", t, func() {
		var gotID, gotUserID string
		var svcErr error
		called := false
		mux := newMux(&mockService{markRead: func(_ context.Context, id, userID string) error {
			called = true
			gotID, gotUserID = id, userID
			return svcErr
		}})
		path := listPath + "/" + notificationID + "/read"

		conveyRouteGuards(mux, http.MethodPatch, path, func(err error) { svcErr = err })

		Convey("The notification is marked for the session user and the call is a 200", func() {
			w := testutil.ServeHTTP(mux, request(http.MethodPatch, path))

			So(w.Code, ShouldEqual, http.StatusOK)
			So(gotID, ShouldEqual, notificationID)
			So(gotUserID, ShouldEqual, "user-123")
		})

		Convey("An id that is not a UUID is a 404 and never reaches the service", func() {
			w := testutil.ServeHTTP(mux, request(http.MethodPatch, listPath+"/not-a-uuid/read"))

			So(w.Code, ShouldEqual, http.StatusNotFound)
			So(called, ShouldBeFalse)
		})

		Convey("A notification that is not the user's is a 404", func() {
			svcErr = notificationsdomain.ErrNotificationNotFound

			So(testutil.ServeHTTP(mux, request(http.MethodPatch, path)).Code, ShouldEqual, http.StatusNotFound)
		})

		Convey("Failing response writes do not panic, on success and on not found", func() {
			So(func() { mux.ServeHTTP(&testutil.ErrWriter{}, request(http.MethodPatch, path)) }, ShouldNotPanic)

			svcErr = notificationsdomain.ErrNotificationNotFound
			So(func() { mux.ServeHTTP(&testutil.ErrWriter{}, request(http.MethodPatch, path)) }, ShouldNotPanic)
		})
	})
}

func TestMarkAllReadRoute(t *testing.T) {
	Convey("PATCH "+markAllPath, t, func() {
		var gotUserID string
		var svcErr error
		mux := newMux(&mockService{
			markAllRead: func(_ context.Context, userID string) (int64, error) {
				gotUserID = userID
				return 5, svcErr
			},
			markRead: func(context.Context, string, string) error {
				panic("the all-read route must not be handled as /{id}/read")
			},
		})

		conveyRouteGuards(mux, http.MethodPatch, markAllPath, func(err error) { svcErr = err })

		Convey("Every unread notification of the session user is marked and the number is returned", func() {
			w := testutil.ServeHTTP(mux, request(http.MethodPatch, markAllPath))

			So(w.Code, ShouldEqual, http.StatusOK)
			So(testutil.DecodeBody(t, w.Body.Bytes())["marked"], ShouldEqual, 5)
			So(gotUserID, ShouldEqual, "user-123")
		})
	})
}
