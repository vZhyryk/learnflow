package activity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	activitydomain "learnflow_backend/internal/activity/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	"github.com/justinas/alice"
	. "github.com/smartystreets/goconvey/convey"
)

type panicService struct{}

func (panicService) GetUserHistory(context.Context, string, pagination.Params) ([]*activitydomain.ActivityLog, int, error) {
	panic("the service must not be reached through the rejecting chain")
}

func TestRegisterActivityRoutes(t *testing.T) {
	Convey("Given the activity routes registered behind a chain that rejects every request", t, func() {
		mux := http.NewServeMux()
		rejectAll := alice.New(func(http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
		})
		RegisterActivityRoutes(mux, panicService{}, rejectAll, testutil.NewTestLogger())

		Convey("When the history is requested, the chain answers and the service is not reached", func() {
			r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/history", http.NoBody)

			So(testutil.ServeHTTP(mux, r).Code, ShouldEqual, http.StatusUnauthorized)
		})
	})
}
