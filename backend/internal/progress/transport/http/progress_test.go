package progresshttp_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	progressdomain "learnflow_backend/internal/progress/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

const (
	completePath = "/api/v1/content/" + testContentID + "/complete"
	myCoursePath = "/api/v1/users/courses/go-backend"
	progressPath = "/api/v1/admin/users/" + testTargetID + "/progress"
)

func TestCompleteContentRoute(t *testing.T) {
	Convey("POST "+completePath, t, func() {
		var gotUser, gotContent string
		var svcErr error
		svc := &mockService{completeContent: func(_ context.Context, userID, contentID string) (*progressdomain.CompleteResult, error) {
			gotUser, gotContent = userID, contentID
			if svcErr != nil {
				return nil, svcErr
			}
			return &progressdomain.CompleteResult{
				ContentItemID: contentID,
				Status:        progressdomain.StatusCompleted,
				CompletedAt:   time.Date(2031, 5, 1, 10, 0, 0, 0, time.UTC),
				Courses:       []progressdomain.CourseChange{{CourseID: "c1", Slug: "go-backend", ProgressPercent: 40, Status: progressdomain.StatusInProgress, JustCompleted: true}},
			}, nil
		}}
		f := newHTTPFixture(svc, http.MethodPost, completePath)

		Convey("It runs behind the user chain", func() {
			So(testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", nil))).Header().Get("X-Chain"), ShouldEqual, "user")
		})

		Convey("No user in context → panics (middleware invariant violated)", func() {
			So(func() { testutil.ServeHTTP(f.Mux, f.NewReq("", nil)) }, ShouldPanic)
		})

		Convey("A completion → 200 with the item and the courses, for the session user", func() {
			w := testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", nil)))

			So(w.Code, ShouldEqual, http.StatusOK)
			result, ok := testutil.DecodeBody(t, w.Body.Bytes())["result"].(map[string]any)
			So(ok, ShouldBeTrue)
			So(result["content_item_id"], ShouldEqual, testContentID)
			So(result["status"], ShouldEqual, "completed")
			courses, ok := result["courses"].([]any)
			So(ok, ShouldBeTrue)
			So(courses, ShouldHaveLength, 1)
			first, ok := courses[0].(map[string]any)
			So(ok, ShouldBeTrue)
			So(first["progress_percent"], ShouldEqual, 40)
			So(first, ShouldNotContainKey, "JustCompleted")
			So(first, ShouldNotContainKey, "just_completed")
			So(gotUser, ShouldEqual, testUserID)
			So(gotContent, ShouldEqual, testContentID)
		})

		Convey("The success response write fails → does not panic", func() {
			So(func() { f.Mux.ServeHTTP(&testutil.ErrWriter{}, withUser(f.NewReq("", nil))) }, ShouldNotPanic)
		})

		Convey("An id that is not a UUID → 400 and the service is not called", func() {
			bad := newHTTPFixture(svc, http.MethodPost, "/api/v1/content/not-a-uuid/complete")
			gotContent = ""

			So(testutil.ServeHTTP(bad.Mux, withUser(bad.NewReq("", nil))).Code, ShouldEqual, http.StatusBadRequest)
			So(gotContent, ShouldBeEmpty)
		})
	})
}

func TestCompleteContentRouteErrors(t *testing.T) {
	Convey("POST "+completePath+" when the service fails", t, func() {
		var svcErr error
		svc := &mockService{completeContent: func(context.Context, string, string) (*progressdomain.CompleteResult, error) {
			return nil, svcErr
		}}
		f := newHTTPFixture(svc, http.MethodPost, completePath)

		Convey("An unknown item → 404", func() {
			svcErr = progressdomain.ErrContentNotFound

			So(testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", nil))).Code, ShouldEqual, http.StatusNotFound)
		})

		Convey("No access → 403", func() {
			svcErr = progressdomain.ErrNoAccess

			So(testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", nil))).Code, ShouldEqual, http.StatusForbidden)
		})

		Convey("An unexpected service error → 500", func() {
			svcErr = testutil.ErrDBUnexpected

			So(testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", nil))).Code, ShouldEqual, http.StatusInternalServerError)
		})

		Convey("The error response write fails → does not panic", func() {
			svcErr = testutil.ErrDBUnexpected

			So(func() { f.Mux.ServeHTTP(&testutil.ErrWriter{}, withUser(f.NewReq("", nil))) }, ShouldNotPanic)
		})
	})
}

func TestListMyCoursesRoute(t *testing.T) {
	Convey("GET /api/v1/users/courses", t, func() {
		var gotUser string
		var gotParams pagination.Params
		var svcErr error
		svc := &mockService{listMyCourses: func(_ context.Context, userID string, params pagination.Params) ([]*progressdomain.CourseProgress, int, error) {
			gotUser, gotParams = userID, params
			if svcErr != nil {
				return nil, 0, svcErr
			}
			return []*progressdomain.CourseProgress{{CourseID: "c1", Slug: "go-backend", ProgressPercent: 40, Status: progressdomain.StatusInProgress}}, 3, nil
		}}
		f := newHTTPFixture(svc, http.MethodGet, "/api/v1/users/courses")

		Convey("The user's courses → 200 with result and count, scoped to the session user", func() {
			w := testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", nil)))

			So(w.Code, ShouldEqual, http.StatusOK)
			body := testutil.DecodeBody(t, w.Body.Bytes())
			result, ok := body["result"].([]any)
			So(ok, ShouldBeTrue)
			So(result, ShouldHaveLength, 1)
			So(body["count"], ShouldEqual, 3)
			So(w.Header().Get("X-Chain"), ShouldEqual, "user")
			So(gotUser, ShouldEqual, testUserID)
		})

		Convey("page and page_size are passed to the service", func() {
			testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", map[string]string{"page": "2", "page_size": "5"})))

			So(gotParams, ShouldResemble, pagination.NewParams(2, 5))
		})

		Convey("An unexpected service error → 500", func() {
			svcErr = testutil.ErrDBUnexpected

			So(testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", nil))).Code, ShouldEqual, http.StatusInternalServerError)
		})
	})
}

func TestGetMyCourseRoute(t *testing.T) {
	Convey("GET "+myCoursePath, t, func() {
		var gotUser, gotSlug string
		var svcErr error
		svc := &mockService{getMyCourse: func(_ context.Context, userID, slug string) (*progressdomain.CourseDetail, error) {
			gotUser, gotSlug = userID, slug
			if svcErr != nil {
				return nil, svcErr
			}
			return &progressdomain.CourseDetail{
				CourseProgress: progressdomain.CourseProgress{CourseID: "c1", Slug: slug, ProgressPercent: 50, Status: progressdomain.StatusInProgress},
				Items:          []progressdomain.ItemProgress{{ContentItemID: testContentID, Title: "One", Position: 1, IsRequired: true, Status: progressdomain.StatusCompleted}},
			}, nil
		}}
		f := newHTTPFixture(svc, http.MethodGet, myCoursePath)

		Convey("The course comes flat with its items, for the slug in the path", func() {
			w := testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", nil)))

			So(gotUser, ShouldEqual, testUserID)
			So(w.Code, ShouldEqual, http.StatusOK)
			result, ok := testutil.DecodeBody(t, w.Body.Bytes())["result"].(map[string]any)
			So(ok, ShouldBeTrue)
			So(result["slug"], ShouldEqual, "go-backend")
			So(result["progress_percent"], ShouldEqual, 50)
			So(result["items"], ShouldHaveLength, 1)
			So(gotSlug, ShouldEqual, "go-backend")
		})

		Convey("A blank slug → 400 and the service is not called", func() {
			blank := newHTTPFixture(svc, http.MethodGet, "/api/v1/users/courses/%20")
			gotSlug = ""

			So(testutil.ServeHTTP(blank.Mux, withUser(blank.NewReq("", nil))).Code, ShouldEqual, http.StatusBadRequest)
			So(gotSlug, ShouldBeEmpty)
		})

		Convey("A course the user cannot see → 404", func() {
			svcErr = progressdomain.ErrCourseNotFound

			So(testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", nil))).Code, ShouldEqual, http.StatusNotFound)
		})

		Convey("An unexpected service error → 500", func() {
			svcErr = testutil.ErrDBUnexpected

			So(testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", nil))).Code, ShouldEqual, http.StatusInternalServerError)
		})
	})
}

func TestGetUserProgressRoute(t *testing.T) {
	Convey("GET "+progressPath, t, func() {
		var gotTarget string
		var gotParams pagination.Params
		var svcErr error
		svc := &mockService{getUserProgress: func(_ context.Context, userID string, params pagination.Params) ([]*progressdomain.CourseDetail, int, error) {
			gotTarget, gotParams = userID, params
			if svcErr != nil {
				return nil, 0, svcErr
			}
			return []*progressdomain.CourseDetail{{CourseProgress: progressdomain.CourseProgress{CourseID: "c1", Slug: "go-backend"}, Items: []progressdomain.ItemProgress{}}}, 1, nil
		}}
		f := newHTTPFixture(svc, http.MethodGet, progressPath)

		Convey("It runs behind the admin chain and reads the user from the path, not from the session", func() {
			w := testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", map[string]string{"page": "2"})))

			So(w.Code, ShouldEqual, http.StatusOK)
			So(w.Header().Get("X-Chain"), ShouldEqual, "admin")
			body := testutil.DecodeBody(t, w.Body.Bytes())
			So(body["result"], ShouldHaveLength, 1)
			So(body["count"], ShouldEqual, 1)
			So(gotTarget, ShouldEqual, testTargetID)
			So(gotParams, ShouldResemble, pagination.NewParams(2, 0))
		})

		Convey("A user id that is not a UUID → 400", func() {
			bad := newHTTPFixture(svc, http.MethodGet, "/api/v1/admin/users/nope/progress")

			So(testutil.ServeHTTP(bad.Mux, withUser(bad.NewReq("", nil))).Code, ShouldEqual, http.StatusBadRequest)
		})

		Convey("An unknown user → 404", func() {
			svcErr = progressdomain.ErrUserNotFound

			So(testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", nil))).Code, ShouldEqual, http.StatusNotFound)
		})

		Convey("An unexpected service error → 500", func() {
			svcErr = testutil.ErrDBUnexpected

			So(testutil.ServeHTTP(f.Mux, withUser(f.NewReq("", nil))).Code, ShouldEqual, http.StatusInternalServerError)
		})
	})
}
