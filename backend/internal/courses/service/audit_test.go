package courseservice

import (
	"context"
	auditdomain "learnflow_backend/internal/audit/domain"
	coursedomain "learnflow_backend/internal/courses/domain"
	"learnflow_backend/internal/shared/testutil"
	"testing"
)

func adminActionCases() []testutil.AdminActionCase {
	ctx := context.Background()
	existing := func(_ context.Context, _ string) (*coursedomain.Course, error) {
		return &coursedomain.Course{ID: "target-1", Slug: "slug"}, nil
	}

	return []testutil.AdminActionCase{
		{
			Name: "Course create",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockCourseRepoRepo{
					getCourseBySlug: func(_ context.Context, _ string) (*coursedomain.Course, error) {
						return nil, coursedomain.ErrCourseNotFound
					},
					createCourse: func(_ context.Context, _ *coursedomain.Course) (*coursedomain.Course, error) {
						return &coursedomain.Course{ID: "target-1"}, nil
					},
				}
				_, err := newTestServiceWithActions(repo, actions).CreateCourse(ctx, coursedomain.CreateCourseRequest{CreatedByUserID: "admin-1"})
				return err
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionCreateItem, TargetType: auditdomain.TargetCourse, TargetID: "target-1"},
		},
		{
			Name: "Course update",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockCourseRepoRepo{
					getCourseByID: existing,
					updateCourse:  alwaysSucceedsUpdate,
				}
				return newTestServiceWithActions(repo, actions).UpdateCourse(ctx, coursedomain.UpdateCourseRequest{ID: "target-1"}, "admin-1")
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionUpdateItem, TargetType: auditdomain.TargetCourse, TargetID: "target-1"},
		},
		{
			Name: "Course publish",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockCourseRepoRepo{
					getCourseByID: validGetCourseByID,
					publishCourse: func(_ context.Context, _, _ string) error { return nil },
				}
				return newTestServiceWithActions(repo, actions).PublishCourse(ctx, "target-1", "admin-1")
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionPublishItem, TargetType: auditdomain.TargetCourse, TargetID: "target-1"},
		},
		{
			Name: "Course archive",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockCourseRepoRepo{archiveCourse: func(_ context.Context, _, _ string) error { return nil }}
				return newTestServiceWithActions(repo, actions).ArchiveCourse(ctx, "target-1", "admin-1")
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionArchiveItem, TargetType: auditdomain.TargetCourse, TargetID: "target-1"},
		},
		{
			Name: "Course delete",
			Run: func(actions *testutil.MockAdminActionRepo) error {
				repo := &mockCourseRepoRepo{deleteCourse: func(_ context.Context, _, _ string) error { return nil }}
				return newTestServiceWithActions(repo, actions).DeleteCourse(ctx, "target-1", "admin-1")
			},
			Want: auditdomain.AdminAction{AdminUserID: "admin-1", ActionType: auditdomain.ActionDeleteItem, TargetType: auditdomain.TargetCourse, TargetID: "target-1"},
		},
	}
}

func TestAdminActionWritten(t *testing.T) {
	testutil.TestAdminActionsWritten(t, "course", adminActionCases())
}

func TestAdminActionFailureIsReturned(t *testing.T) {
	testutil.TestAdminActionsFailureReturned(t, "course", adminActionCases())
}
