package progresshttp_test

import (
	"context"
	"net/http"

	authdomain "learnflow_backend/internal/auth/domain"
	progressdomain "learnflow_backend/internal/progress/domain"
	progresshttp "learnflow_backend/internal/progress/transport/http"
	appcontext "learnflow_backend/internal/shared/context"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	"github.com/justinas/alice"
)

const (
	testUserID    = "11111111-1111-1111-1111-111111111111"
	testContentID = "22222222-2222-2222-2222-222222222222"
	testTargetID  = "55555555-5555-5555-5555-555555555555"
)

func withUser(r *http.Request) *http.Request {
	return r.WithContext(appcontext.WithUser(r.Context(), &authdomain.User{ID: testUserID}))
}

type mockService struct {
	completeContent func(ctx context.Context, userID, contentID string) (*progressdomain.CompleteResult, error)
	listMyCourses   func(ctx context.Context, userID string, params pagination.Params) ([]*progressdomain.CourseProgress, int, error)
	getMyCourse     func(ctx context.Context, userID, slug string) (*progressdomain.CourseDetail, error)
	getUserProgress func(ctx context.Context, userID string, params pagination.Params) ([]*progressdomain.CourseDetail, int, error)
}

func (m *mockService) CompleteContent(ctx context.Context, userID, contentID string) (*progressdomain.CompleteResult, error) {
	if m.completeContent == nil {
		panic("mockService.completeContent not set")
	}

	return m.completeContent(ctx, userID, contentID)
}

func (m *mockService) ListMyCourses(ctx context.Context, userID string, params pagination.Params) ([]*progressdomain.CourseProgress, int, error) {
	if m.listMyCourses == nil {
		panic("mockService.listMyCourses not set")
	}

	return m.listMyCourses(ctx, userID, params)
}

func (m *mockService) GetMyCourse(ctx context.Context, userID, slug string) (*progressdomain.CourseDetail, error) {
	if m.getMyCourse == nil {
		panic("mockService.getMyCourse not set")
	}

	return m.getMyCourse(ctx, userID, slug)
}

func (m *mockService) GetUserProgress(ctx context.Context, userID string, params pagination.Params) ([]*progressdomain.CourseDetail, int, error) {
	if m.getUserProgress == nil {
		panic("mockService.getUserProgress not set")
	}

	return m.getUserProgress(ctx, userID, params)
}

// chainMarker returns a chain that tags the response, so a test can tell which chain guarded a route.
func chainMarker(name string) alice.Chain {
	return alice.New(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Chain", name)
			next.ServeHTTP(w, r)
		})
	})
}

func newHTTPFixture(svc *mockService, method, path string) *testutil.HTTPFixture {
	mux := http.NewServeMux()
	progresshttp.NewHTTPHandler(svc, testutil.NewTestLogger()).RegisterRoutes(mux, chainMarker("user"), chainMarker("admin"))

	return testutil.NewHTTPFixture(mux, method, path)
}
