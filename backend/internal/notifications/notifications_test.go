package notifications

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	notificationsdomain "learnflow_backend/internal/notifications/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	"github.com/justinas/alice"
	. "github.com/smartystreets/goconvey/convey"
)

type panicService struct{}

func (panicService) GetInbox(context.Context, string, pagination.Params, bool) (*notificationsdomain.Inbox, error) {
	panic("the service must not be reached through the rejecting chain")
}

func (panicService) MarkRead(context.Context, string, string) error {
	panic("the service must not be reached through the rejecting chain")
}

func (panicService) MarkAllRead(context.Context, string) (int64, error) {
	panic("the service must not be reached through the rejecting chain")
}

func TestRegisterNotificationsRoutes(t *testing.T) {
	Convey("Given the notification routes registered behind a chain that rejects every request", t, func() {
		mux := http.NewServeMux()
		rejectAll := alice.New(func(http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
		})
		RegisterNotificationsRoutes(mux, panicService{}, rejectAll, testutil.NewTestLogger())

		Convey("When any of the three routes is requested, the chain answers and the service is not reached", func() {
			for _, route := range []struct{ method, path string }{
				{http.MethodGet, "/api/v1/notifications"},
				{http.MethodPatch, "/api/v1/notifications/read"},
				{http.MethodPatch, "/api/v1/notifications/22222222-2222-4222-8222-222222222222/read"},
			} {
				r := httptest.NewRequestWithContext(context.Background(), route.method, route.path, http.NoBody)

				So(testutil.ServeHTTP(mux, r).Code, ShouldEqual, http.StatusUnauthorized)
			}
		})
	})
}
