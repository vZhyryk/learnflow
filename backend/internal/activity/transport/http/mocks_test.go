package activityhttp_test

import (
	"context"
	"net/http"

	activitydomain "learnflow_backend/internal/activity/domain"
	activityhttp "learnflow_backend/internal/activity/transport/http"
	authdomain "learnflow_backend/internal/auth/domain"
	appcontext "learnflow_backend/internal/shared/context"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	"github.com/justinas/alice"
)

const testUserID = "11111111-1111-1111-1111-111111111111"

func withUser(r *http.Request) *http.Request {
	return r.WithContext(appcontext.WithUser(r.Context(), &authdomain.User{ID: testUserID}))
}

type mockService struct {
	getUserHistory func(ctx context.Context, userID string, params pagination.Params) ([]*activitydomain.ActivityLog, int, error)
}

func (m *mockService) GetUserHistory(ctx context.Context, userID string, params pagination.Params) ([]*activitydomain.ActivityLog, int, error) {
	if m.getUserHistory == nil {
		panic("mockService.GetUserHistory not set")
	}

	return m.getUserHistory(ctx, userID, params)
}

func newHTTPFixture(svc *mockService, method, path string) *testutil.HTTPFixture {
	h := activityhttp.NewHTTPHandler(svc, testutil.NewTestLogger())
	mux := http.NewServeMux()
	h.RegisterRoutes(mux, alice.Chain{})

	return testutil.NewHTTPFixture(mux, method, path)
}
