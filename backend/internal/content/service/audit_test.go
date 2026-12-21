package contentservice

import (
	"context"
	auditdomain "learnflow_backend/internal/audit/domain"
	contentdomain "learnflow_backend/internal/content/domain"
	"learnflow_backend/internal/shared/testutil"
	"testing"
)

func adminActionCases() []testutil.AdminActionCase {
	ctx := context.Background()
	existing := func(_ context.Context, _ string) (*contentdomain.ContentItem, error) {
		return &contentdomain.ContentItem{ID: "target-1", Slug: "slug"}, nil
	}

	return []testutil.AdminActionCase{
		{
			Name: "ContentItem create",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockContentItemRepo{
					getContentItemBySlug: func(_ context.Context, _ string) (*contentdomain.ContentItem, error) {
						return nil, contentdomain.ErrContentItemNotFound
					},
					createContentItem: func(_ context.Context, _ *contentdomain.ContentItem) (*contentdomain.ContentItem, error) {
						return &contentdomain.ContentItem{ID: "target-1"}, nil
					},
				}
				_, err := newTestServiceWithActions(repo, actions).CreateContentItem(ctx, contentdomain.CreateContentItemRequest{CreatedByUserID: "admin-1"})
				return err
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionCreateItem, TargetType: auditdomain.TargetContentItem, TargetID: "target-1"},
		},
		{
			Name: "ContentItem update",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockContentItemRepo{
					getContentItemByID: existing,
					updateContentItem:  alwaysSucceedsUpdate,
				}
				return newTestServiceWithActions(repo, actions).UpdateContentItem(ctx, contentdomain.UpdateContentItemRequest{ID: "target-1"}, "admin-1")
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionUpdateItem, TargetType: auditdomain.TargetContentItem, TargetID: "target-1"},
		},
		{
			Name: "ContentItem publish",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockContentItemRepo{
					getContentItemByID: validGetContentItemByID,
					publishContentItem: func(_ context.Context, _, _ string) error { return nil },
				}
				return newTestServiceWithActions(repo, actions).PublishContentItem(ctx, "target-1", "admin-1")
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionPublishItem, TargetType: auditdomain.TargetContentItem, TargetID: "target-1"},
		},
		{
			Name: "ContentItem archive",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockContentItemRepo{archiveContentItem: func(_ context.Context, _, _ string) error { return nil }}
				return newTestServiceWithActions(repo, actions).ArchiveContentItem(ctx, "target-1", "admin-1")
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionArchiveItem, TargetType: auditdomain.TargetContentItem, TargetID: "target-1"},
		},
		{
			Name: "ContentItem delete",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockContentItemRepo{deleteContentItem: func(_ context.Context, _, _ string) error { return nil }}
				return newTestServiceWithActions(repo, actions).DeleteContentItem(ctx, "target-1", "admin-1")
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionDeleteItem, TargetType: auditdomain.TargetContentItem, TargetID: "target-1"},
		},
	}
}

func TestAdminActionWritten(t *testing.T) {
	testutil.TestAdminActionsWritten(t, "ContentItem", adminActionCases())
}

func TestAdminActionFailureIsReturned(t *testing.T) {
	testutil.TestAdminActionsFailureReturned(t, "ContentItem", adminActionCases())
}
