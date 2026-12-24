package progressservice

import (
	"context"
	"encoding/json"

	progressdomain "learnflow_backend/internal/progress/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"
)

type mockRepo struct {
	recalculateCourseByID       func(ctx context.Context, userID, courseID string) ([]progressdomain.CourseChange, error)
	contentExists               func(ctx context.Context, contentID string) (bool, error)
	lockUserProgress            func(ctx context.Context, userID string) error
	completeContent             func(ctx context.Context, userID, contentID string) (progressdomain.CompletedContent, error)
	recalculateCoursesByContent func(ctx context.Context, userID, contentID string) ([]progressdomain.CourseChange, error)
	listUserCourses             func(ctx context.Context, userID string, params pagination.Params) ([]*progressdomain.CourseProgress, int, error)
	getUserCourse               func(ctx context.Context, userID, slug string) (*progressdomain.CourseDetail, error)
	getCourseItems              func(ctx context.Context, userID string, courseIDs []string) (map[string][]progressdomain.ItemProgress, error)
	userExists                  func(ctx context.Context, userID string) (bool, error)
}

// CheckIfContentItemExistsActiveByID lets mockRepo stand in for the content checker too.
func (m *mockRepo) CheckIfContentItemExistsActiveByID(ctx context.Context, contentID string) (bool, error) {
	if m.contentExists == nil {
		panic("mockRepo.contentExists not set")
	}

	return m.contentExists(ctx, contentID)
}

func (m *mockRepo) LockUserProgress(ctx context.Context, userID string) error {
	if m.lockUserProgress == nil {
		panic("mockRepo.lockUserProgress not set")
	}

	return m.lockUserProgress(ctx, userID)
}

func (m *mockRepo) CompleteContent(ctx context.Context, userID, contentID string) (progressdomain.CompletedContent, error) {
	if m.completeContent == nil {
		panic("mockRepo.completeContent not set")
	}

	return m.completeContent(ctx, userID, contentID)
}

func (m *mockRepo) RecalculateCoursesByContent(ctx context.Context, userID, contentID string) ([]progressdomain.CourseChange, error) {
	if m.recalculateCoursesByContent == nil {
		panic("mockRepo.recalculateCoursesByContent not set")
	}

	return m.recalculateCoursesByContent(ctx, userID, contentID)
}

func (m *mockRepo) RecalculateCourseByID(ctx context.Context, userID, courseID string) ([]progressdomain.CourseChange, error) {
	if m.recalculateCourseByID == nil {
		panic("mockRepo.recalculateCourseByID not set")
	}

	return m.recalculateCourseByID(ctx, userID, courseID)
}

func (m *mockRepo) ListUserCourses(ctx context.Context, userID string, params pagination.Params) ([]*progressdomain.CourseProgress, int, error) {
	if m.listUserCourses == nil {
		panic("mockRepo.listUserCourses not set")
	}

	return m.listUserCourses(ctx, userID, params)
}

func (m *mockRepo) GetUserCourse(ctx context.Context, userID, slug string) (*progressdomain.CourseDetail, error) {
	if m.getUserCourse == nil {
		panic("mockRepo.getUserCourse not set")
	}

	return m.getUserCourse(ctx, userID, slug)
}

func (m *mockRepo) GetCourseItems(ctx context.Context, userID string, courseIDs []string) (map[string][]progressdomain.ItemProgress, error) {
	if m.getCourseItems == nil {
		panic("mockRepo.getCourseItems not set")
	}

	return m.getCourseItems(ctx, userID, courseIDs)
}

func (m *mockRepo) UserExists(ctx context.Context, userID string) (bool, error) {
	if m.userExists == nil {
		panic("mockRepo.userExists not set")
	}

	return m.userExists(ctx, userID)
}

type mockAccess struct {
	hasAccessContent func(ctx context.Context, userID, contentID string) (bool, error)
}

func (m *mockAccess) HasAccessContent(ctx context.Context, userID, contentID string) (bool, error) {
	if m.hasAccessContent == nil {
		panic("mockAccess.hasAccessContent not set")
	}

	return m.hasAccessContent(ctx, userID, contentID)
}

// loggedActivity is one activity_log row the service asked to write.
type loggedActivity struct {
	userID, eventType, resourceType, resourceID string
}

type mockActivity struct {
	logged []loggedActivity
	err    error
}

func (m *mockActivity) InsertLog(_ context.Context, userID *string, eventType, resourceType, resourceID string, _ json.RawMessage) error {
	if m.err != nil {
		return m.err
	}
	m.logged = append(m.logged, loggedActivity{*userID, eventType, resourceType, resourceID})

	return nil
}

// allowedRepo returns a repository mock where the content exists and every write succeeds with the given changes.
func allowedRepo(done progressdomain.CompletedContent, changes []progressdomain.CourseChange) *mockRepo {
	return &mockRepo{
		contentExists:    func(context.Context, string) (bool, error) { return true, nil },
		lockUserProgress: func(context.Context, string) error { return nil },
		completeContent: func(context.Context, string, string) (progressdomain.CompletedContent, error) {
			return done, nil
		},
		recalculateCoursesByContent: func(context.Context, string, string) ([]progressdomain.CourseChange, error) {
			return changes, nil
		},
	}
}

func grantAccess() *mockAccess {
	return &mockAccess{hasAccessContent: func(context.Context, string, string) (bool, error) { return true, nil }}
}

func newTestService(repo *mockRepo, access *mockAccess, activity *mockActivity) *Service {
	return New(repo, repo, access, activity, testutil.NoopTransactor{})
}
