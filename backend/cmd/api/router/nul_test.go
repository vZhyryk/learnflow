package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
)

func TestRejectNULBytes(t *testing.T) {
	Convey("Given the NUL-byte guard", t, func() {
		handler := newTestRouteHandler().RejectNULBytes(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		serve := func(target string) *httptest.ResponseRecorder {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))

			return rec
		}
		status := func(target string) int { return serve(target).Code }

		Convey("A NUL byte in the path or query is refused and clean requests pass", func() {
			refused := serve("/api/v1/content/a%00b")
			So(refused.Code, ShouldEqual, http.StatusBadRequest)
			So(refused.Header().Get("Content-Type"), ShouldEqual, "application/json")
			So(refused.Body.String(), ShouldContainSubstring, "null characters")
			So(status("/api/v1/content?q=%00"), ShouldEqual, http.StatusBadRequest)
			So(status("/api/v1/content/ab?q=1"), ShouldEqual, http.StatusNoContent)
		})
	})
}
