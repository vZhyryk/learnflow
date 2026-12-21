package reviewservice

import (
	"context"
	auditdomain "learnflow_backend/internal/audit/domain"
	reviewdomain "learnflow_backend/internal/review/domain"
	"learnflow_backend/internal/shared/testutil"
	"testing"
)

func reviewAction(actionType auditdomain.AdminActionType) auditdomain.AdminAction {
	return auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: actionType, TargetType: auditdomain.TargetReview, TargetID: "target-1"}
}

func courseActionCases() []testutil.AdminActionCase {
	ctx := context.Background()
	nothing := func(_ context.Context, _, _ string) error { return nil }

	repo := &mockReviewRepo{
		getCourseReviewByUserAndCourseID: func(_ context.Context, _, _ string) (*reviewdomain.CourseReview, error) {
			return nil, reviewdomain.ErrReviewNotFound
		},
		createCourseReview: func(_ context.Context, _ *reviewdomain.CourseReview) (*reviewdomain.CourseReview, error) {
			return &reviewdomain.CourseReview{ID: "target-1"}, nil
		},
		getCourseReviewByID: func(_ context.Context, _ string) (*reviewdomain.CourseReview, error) {
			return &reviewdomain.CourseReview{ID: "target-1"}, nil
		},
		updateCourseReview: func(_ context.Context, _ *reviewdomain.CourseReview) error { return nil },
		deleteCourseReview: nothing,
	}
	return []testutil.AdminActionCase{
		{
			Name: "course review create (admin)",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				_, err := courseSvc(repo, actions).CreateCourseReviewAdmin(ctx, reviewdomain.CreateCourseReviewRequest{UserID: "admin-1"})
				return err
			},
			Want: reviewAction(auditdomain.ActionCreateItem),
		},
		{
			Name: "course review update (admin)",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				return courseSvc(repo, actions).UpdateCourseReviewAdmin(ctx, reviewdomain.UpdateCourseReviewRequest{ReviewID: "target-1", UserID: "admin-1"})
			},
			Want: reviewAction(auditdomain.ActionUpdateItem),
		},
		{
			Name: "course review delete (admin)",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				return courseSvc(repo, actions).DeleteCourseReviewAdmin(ctx, "target-1", "admin-1")
			},
			Want: reviewAction(auditdomain.ActionDeleteItem),
		},
	}
}

func contentActionCases() []testutil.AdminActionCase {
	ctx := context.Background()
	nothing := func(_ context.Context, _, _ string) error { return nil }

	repo := &mockReviewRepo{
		getContentReviewByUserAndContentID: func(_ context.Context, _, _ string) (*reviewdomain.ContentReview, error) {
			return nil, reviewdomain.ErrReviewNotFound
		},
		createContentReview: func(_ context.Context, _ *reviewdomain.ContentReview) (*reviewdomain.ContentReview, error) {
			return &reviewdomain.ContentReview{ID: "target-1"}, nil
		},
		getContentReviewByID: func(_ context.Context, _ string) (*reviewdomain.ContentReview, error) {
			return &reviewdomain.ContentReview{ID: "target-1"}, nil
		},
		updateContentReview: func(_ context.Context, _ *reviewdomain.ContentReview) error { return nil },
		deleteContentReview: nothing,
	}
	return []testutil.AdminActionCase{
		{
			Name: "content review create (admin)",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				_, err := contentSvc(repo, actions).CreateContentReviewAdmin(ctx, reviewdomain.CreateContentReviewRequest{UserID: "admin-1"})
				return err
			},
			Want: reviewAction(auditdomain.ActionCreateItem),
		},
		{
			Name: "content review update (admin)",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				return contentSvc(repo, actions).UpdateContentReviewAdmin(ctx, reviewdomain.UpdateContentReviewRequest{ReviewID: "target-1", UserID: "admin-1"})
			},
			Want: reviewAction(auditdomain.ActionUpdateItem),
		},
		{
			Name: "content review delete (admin)",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				return contentSvc(repo, actions).DeleteContentReviewAdmin(ctx, "target-1", "admin-1")
			},
			Want: reviewAction(auditdomain.ActionDeleteItem),
		},
	}
}

func articleActionCases() []testutil.AdminActionCase {
	ctx := context.Background()
	nothing := func(_ context.Context, _, _ string) error { return nil }

	repo := &mockReviewRepo{
		getArticleReviewByUserAndArticleID: func(_ context.Context, _, _ string) (*reviewdomain.ArticleReview, error) {
			return nil, reviewdomain.ErrReviewNotFound
		},
		createArticleReview: func(_ context.Context, _ *reviewdomain.ArticleReview) (*reviewdomain.ArticleReview, error) {
			return &reviewdomain.ArticleReview{ID: "target-1"}, nil
		},
		getArticleReviewByID: func(_ context.Context, _ string) (*reviewdomain.ArticleReview, error) {
			return &reviewdomain.ArticleReview{ID: "target-1"}, nil
		},
		updateArticleReview: func(_ context.Context, _ *reviewdomain.ArticleReview) error { return nil },
		deleteArticleReview: nothing,
	}
	return []testutil.AdminActionCase{
		{
			Name: "article review create (admin)",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				_, err := articleSvc(repo, actions).CreateArticleReviewAdmin(ctx, reviewdomain.CreateArticleReviewRequest{UserID: "admin-1"})
				return err
			},
			Want: reviewAction(auditdomain.ActionCreateItem),
		},
		{
			Name: "article review update (admin)",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				return articleSvc(repo, actions).UpdateArticleReviewAdmin(ctx, reviewdomain.UpdateArticleReviewRequest{ReviewID: "target-1", UserID: "admin-1"})
			},
			Want: reviewAction(auditdomain.ActionUpdateItem),
		},
		{
			Name: "article review delete (admin)",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				return articleSvc(repo, actions).DeleteArticleReviewAdmin(ctx, "target-1", "admin-1")
			},
			Want: reviewAction(auditdomain.ActionDeleteItem),
		},
	}
}

func adminActionCases() []testutil.AdminActionCase {
	cases := courseActionCases()
	cases = append(cases, contentActionCases()...)

	return append(cases, articleActionCases()...)
}

func TestAdminActionWritten(t *testing.T) {
	testutil.TestAdminActionsWritten(t, "review", adminActionCases())
}

func TestAdminActionFailureIsReturned(t *testing.T) {
	testutil.TestAdminActionsFailureReturned(t, "review", adminActionCases())
}

func courseSvc(repo *mockReviewRepo, actions *testutil.MockAdminActionRepo) *Service {
	return newTestServiceWithActions(repo, &mockReviewRepo{}, &mockReviewRepo{}, actions)
}

func contentSvc(repo *mockReviewRepo, actions *testutil.MockAdminActionRepo) *Service {
	return newTestServiceWithActions(&mockReviewRepo{}, repo, &mockReviewRepo{}, actions)
}

func articleSvc(repo *mockReviewRepo, actions *testutil.MockAdminActionRepo) *Service {
	return newTestServiceWithActions(&mockReviewRepo{}, &mockReviewRepo{}, repo, actions)
}
