package articleservice

import (
	"context"
	articledomain "learnflow_backend/internal/article/domain"
	auditdomain "learnflow_backend/internal/audit/domain"
	"learnflow_backend/internal/shared/testutil"
	"testing"
)

func adminActionCases() []testutil.AdminActionCase {
	ctx := context.Background()
	existing := func(_ context.Context, _ string) (*articledomain.Article, error) {
		return &articledomain.Article{ID: "target-1", Slug: "slug"}, nil
	}

	return []testutil.AdminActionCase{
		{
			Name: "Article create",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockArticleRepo{
					getArticleBySlug: func(_ context.Context, _ string) (*articledomain.Article, error) {
						return nil, articledomain.ErrArticleNotFound
					},
					createArticle: func(_ context.Context, _ *articledomain.Article) (*articledomain.Article, error) {
						return &articledomain.Article{ID: "target-1"}, nil
					},
				}
				_, err := newTestServiceWithActions(repo, actions).CreateArticle(ctx, articledomain.CreateArticleRequest{CreatedByUserID: "admin-1"})
				return err
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionCreateItem, TargetType: auditdomain.TargetArticle, TargetID: "target-1"},
		},
		{
			Name: "Article update",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockArticleRepo{
					getArticleByID: existing,
					updateArticle:  alwaysSucceedsUpdate,
				}
				return newTestServiceWithActions(repo, actions).UpdateArticle(ctx, articledomain.UpdateArticleRequest{ID: "target-1"}, "admin-1")
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionUpdateItem, TargetType: auditdomain.TargetArticle, TargetID: "target-1"},
		},
		{
			Name: "Article publish",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockArticleRepo{
					getArticleByID: validGetArticleByID,
					publishArticle: func(_ context.Context, _, _ string) error { return nil },
				}
				return newTestServiceWithActions(repo, actions).PublishArticle(ctx, "target-1", "admin-1")
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionPublishItem, TargetType: auditdomain.TargetArticle, TargetID: "target-1"},
		},
		{
			Name: "Article archive",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockArticleRepo{archiveArticle: func(_ context.Context, _, _ string) error { return nil }}
				return newTestServiceWithActions(repo, actions).ArchiveArticle(ctx, "target-1", "admin-1")
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionArchiveItem, TargetType: auditdomain.TargetArticle, TargetID: "target-1"},
		},
		{
			Name: "Article delete",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockArticleRepo{deleteArticle: func(_ context.Context, _, _ string) error { return nil }}
				return newTestServiceWithActions(repo, actions).DeleteArticle(ctx, "target-1", "admin-1")
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionDeleteItem, TargetType: auditdomain.TargetArticle, TargetID: "target-1"},
		},
	}
}

func TestAdminActionWritten(t *testing.T) {
	testutil.TestAdminActionsWritten(t, "article", adminActionCases())
}

func TestAdminActionFailureIsReturned(t *testing.T) {
	testutil.TestAdminActionsFailureReturned(t, "article", adminActionCases())
}
