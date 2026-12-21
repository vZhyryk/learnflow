package activityhttp_test

import (
	"context"
	"net/http"
	"testing"

	activitydomain "learnflow_backend/internal/activity/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

const historyPath = "/api/v1/history"

func TestGetUserHistoryRoute(t *testing.T) {
	Convey("GET "+historyPath, t, func() {
		var gotUserID string
		var gotParams pagination.Params
		var svcErr error
		svc := &mockService{getUserHistory: func(_ context.Context, userID string, params pagination.Params) ([]*activitydomain.ActivityLog, int, error) {
			gotUserID, gotParams = userID, params
			if svcErr != nil {
				return nil, 0, svcErr
			}
			return []*activitydomain.ActivityLog{{ID: "a-1", EventType: activitydomain.EventTypeCreate, ResourceType: activitydomain.ResourceTypeBooking}}, 9, nil
		}}
		f := newHTTPFixture(svc, http.MethodGet, historyPath)

		Convey("No user in context → panics (middleware invariant violated)", func() {
			So(func() { testutil.ServeHTTP(f.Mux, f.NewReq("", nil)) }, ShouldPanic)
		})

		Convey("A request → 200 with the history and total, scoped to the session user", func() {
			w := testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", nil)))

			So(w.Code, ShouldEqual, http.StatusOK)
			body := testutil.DecodeBody(t, w.Body.Bytes())
			history, ok := body["history"].([]any)
			So(ok, ShouldBeTrue)
			So(history, ShouldHaveLength, 1)
			first, ok := history[0].(map[string]any)
			So(ok, ShouldBeTrue)
			So(first["id"], ShouldEqual, "a-1")
			So(body["total"], ShouldEqual, 9)
			So(gotUserID, ShouldEqual, testUserID)
		})

		Convey("page and page_size query values are passed to the service", func() {
			testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", map[string]string{"page": "3", "page_size": "10"})))

			So(gotParams, ShouldResemble, pagination.NewParams(3, 10))
		})

		Convey("An unexpected service error → 500", func() {
			svcErr = testutil.ErrDBUnexpected

			So(testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", nil))).Code, ShouldEqual, http.StatusInternalServerError)
		})

		Convey("The success response write fails → does not panic", func() {
			So(func() { f.Mux.ServeHTTP(&testutil.ErrWriter{}, withUser(f.NewReq("", nil))) }, ShouldNotPanic)
		})
	})
}
