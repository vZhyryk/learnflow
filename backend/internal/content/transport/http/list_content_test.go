package contenthttp_test

import (
	"context"
	contentdomain "learnflow_backend/internal/content/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"
	"net/http"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
)

func TestListContentItem(t *testing.T) {
	Convey("GET /api/v1/content", t, func() {
		var svcErr error

		svc := &mockService{
			getAllContentItems: func(_ context.Context, _ contentdomain.ContentItemStatus, _ pagination.Params) ([]*contentdomain.ContentItem, int, error) {
				return []*contentdomain.ContentItem{}, 3, svcErr
			},
		}

		f := newHTTPFixture(svc, http.MethodGet, "/api/v1/content")
		mux, newReq := f.mux, f.newReq

		Convey("No user in context → still succeeds (public route)", func() {
			w := testutil.ServeHTTP(mux, newReq("", nil))
			So(w.Code, ShouldEqual, http.StatusOK)
		})

		Convey("The paid content is not given out", func() {
			svc.getAllContentItems = func(context.Context, contentdomain.ContentItemStatus, pagination.Params) ([]*contentdomain.ContentItem, int, error) {
				return []*contentdomain.ContentItem{{Slug: "s", Body: testutil.Ptr("chapter one")}}, 1, nil
			}

			w := testutil.ServeHTTP(mux, newReq("", nil))

			So(w.Body.String(), ShouldNotContainSubstring, "chapter one")
		})

		Convey("Unexpected service error → 500", func() {
			svcErr = testutil.ErrDBUnexpected
			w := testutil.ServeHTTP(mux, withUser(newReq("", nil)))
			So(w.Code, ShouldEqual, http.StatusInternalServerError)
		})

		Convey("Valid request → 200 with message", func() {
			w := testutil.ServeHTTP(mux, withUser(newReq("", nil)))
			So(w.Code, ShouldEqual, http.StatusOK)
			body := decodeBody(t, w.Body.Bytes())
			So(body["content_items"], ShouldNotBeNil)
			So(body["total"], ShouldEqual, 3)
		})

		Convey("Valid request and the success response write fails → does not panic", func() {
			So(func() {
				mux.ServeHTTP(&errWriter{}, withUser(newReq("", nil)))
			}, ShouldNotPanic)
		})
	})
}
