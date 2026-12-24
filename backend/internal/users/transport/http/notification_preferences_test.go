package usershttp_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"learnflow_backend/internal/shared/testutil"
	usersdomain "learnflow_backend/internal/users/domain"
	usershttp "learnflow_backend/internal/users/transport/http"

	. "github.com/smartystreets/goconvey/convey"
)

const prefsPath = "/api/v1/users/notification-preferences"

type prefsFixture struct {
	mux     *http.ServeMux
	svcErr  error
	gotReq  usersdomain.ChangeNotificationPreferencesRequest
	changes int
	gotUser string
	stored  *usersdomain.NotificationPreferences
	changed *usersdomain.NotificationPreferences
}

func newPrefsFixture() *prefsFixture {
	f := &prefsFixture{
		stored:  &usersdomain.NotificationPreferences{EmailOnAnnouncement: true, EmailOnSupportReply: false, EmailOnSupportMessage: true},
		changed: &usersdomain.NotificationPreferences{EmailOnAnnouncement: false, EmailOnSupportReply: true, EmailOnSupportMessage: true},
	}
	svc := &mockService{
		getNotificationPreferences: func(_ context.Context, userID string) (*usersdomain.NotificationPreferences, error) {
			f.gotUser = userID
			return f.stored, f.svcErr
		},
		changeNotificationPreferences: func(_ context.Context, req usersdomain.ChangeNotificationPreferencesRequest) (*usersdomain.NotificationPreferences, error) {
			f.gotReq = req
			f.changes++
			return f.changed, f.svcErr
		},
	}
	handler := usershttp.NewHTTPHandler(svc, testutil.NewTestLogger())
	f.mux = http.NewServeMux()
	handler.RegisterRoutes(f.mux, noopChain())

	return f
}

func (f *prefsFixture) get() *http.Request {
	return httptest.NewRequestWithContext(context.Background(), http.MethodGet, prefsPath, http.NoBody)
}

func (f *prefsFixture) patch(body string) *http.Request {
	return httptest.NewRequestWithContext(context.Background(), http.MethodPatch, prefsPath, strings.NewReader(body))
}

func TestGetNotificationPreferencesRoute(t *testing.T) {
	Convey("GET "+prefsPath, t, func() {
		f := newPrefsFixture()

		Convey("No user in context panics (middleware invariant violated)", func() {
			So(func() { testutil.ServeHTTP(f.mux, f.get()) }, ShouldPanic)
		})

		Convey("The session user's flags are returned under preferences", func() {
			w := testutil.ServeHTTP(f.mux, withUser(f.get()))

			So(w.Code, ShouldEqual, http.StatusOK)
			prefs, ok := decodeBody(t, w.Body.Bytes())["preferences"].(map[string]any)
			So(ok, ShouldBeTrue)
			So(prefs["email_on_announcement"], ShouldEqual, true)
			So(prefs["email_on_support_reply"], ShouldEqual, false)
			So(prefs["email_on_support_message"], ShouldEqual, true)
			So(f.gotUser, ShouldEqual, "user-123")
		})

		Convey("A failing response write does not panic", func() {
			So(func() { f.mux.ServeHTTP(&errWriter{}, withUser(f.get())) }, ShouldNotPanic)
		})

		Convey("An unexpected service error is a 500", func() {
			f.svcErr = testutil.ErrDBUnexpected

			So(testutil.ServeHTTP(f.mux, withUser(f.get())).Code, ShouldEqual, http.StatusInternalServerError)
		})
	})
}

func TestChangeNotificationPreferencesRoute(t *testing.T) {
	Convey("PATCH "+prefsPath, t, func() {
		f := newPrefsFixture()

		Convey("No user in context panics (middleware invariant violated)", func() {
			So(func() { testutil.ServeHTTP(f.mux, f.patch(`{"email_on_announcement":false}`)) }, ShouldPanic)
		})

		Convey("A partial update passes only the sent flag and the session user, and returns the full flags", func() {
			w := testutil.ServeHTTP(f.mux, withUser(f.patch(`{"email_on_announcement":false}`)))

			So(w.Code, ShouldEqual, http.StatusOK)
			So(f.gotReq.UserID, ShouldNotBeNil)
			So(*f.gotReq.UserID, ShouldEqual, "user-123")
			So(f.gotReq.EmailOnAnnouncement, ShouldNotBeNil)
			So(*f.gotReq.EmailOnAnnouncement, ShouldBeFalse)
			So(f.gotReq.EmailOnSupportReply, ShouldBeNil)
			So(f.gotReq.EmailOnSupportMessage, ShouldBeNil)
			prefs, ok := decodeBody(t, w.Body.Bytes())["preferences"].(map[string]any)
			So(ok, ShouldBeTrue)
			So(prefs, ShouldHaveLength, 3)
			So(prefs["email_on_announcement"], ShouldEqual, false)
		})

		Convey("A flag sent as false is passed as false, not dropped as unset", func() {
			testutil.ServeHTTP(f.mux, withUser(f.patch(`{"email_on_support_reply":false}`)))

			So(f.gotReq.EmailOnSupportReply, ShouldNotBeNil)
			So(*f.gotReq.EmailOnSupportReply, ShouldBeFalse)
		})

		Convey("An empty object is a 400, nothing changes", func() {
			So(testutil.ServeHTTP(f.mux, withUser(f.patch(`{}`))).Code, ShouldEqual, http.StatusBadRequest)
			So(f.changes, ShouldEqual, 0)
		})

		Convey("Invalid JSON is a 400", func() {
			So(testutil.ServeHTTP(f.mux, withUser(f.patch(`{bad json`))).Code, ShouldEqual, http.StatusBadRequest)
			So(f.changes, ShouldEqual, 0)
		})

		Convey("A flag of the wrong type is a 400", func() {
			So(testutil.ServeHTTP(f.mux, withUser(f.patch(`{"email_on_announcement":"no"}`))).Code, ShouldEqual, http.StatusBadRequest)
			So(f.changes, ShouldEqual, 0)
		})

		Convey("A user_id sent by the client is rejected, so it cannot pick another user's row", func() {
			w := testutil.ServeHTTP(f.mux, withUser(f.patch(`{"user_id":"someone-else","email_on_announcement":false}`)))

			So(w.Code, ShouldEqual, http.StatusBadRequest)
			So(f.changes, ShouldEqual, 0)
		})

		Convey("A flag outside the three opt-out emails is rejected", func() {
			So(testutil.ServeHTTP(f.mux, withUser(f.patch(`{"email_on_booking_cancelled":false}`))).Code, ShouldEqual, http.StatusBadRequest)
			So(f.changes, ShouldEqual, 0)
		})

		Convey("A failing response write does not panic", func() {
			So(func() { f.mux.ServeHTTP(&errWriter{}, withUser(f.patch(`{"email_on_announcement":false}`))) }, ShouldNotPanic)
		})

		Convey("An unexpected service error is a 500", func() {
			f.svcErr = testutil.ErrDBUnexpected

			So(testutil.ServeHTTP(f.mux, withUser(f.patch(`{"email_on_announcement":false}`))).Code, ShouldEqual, http.StatusInternalServerError)
		})
	})
}
