package progressservice

import (
	"context"
	"testing"
	"time"

	progressdomain "learnflow_backend/internal/progress/domain"
	apperrors "learnflow_backend/internal/shared/errors"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

const (
	userID    = "11111111-1111-1111-1111-111111111111"
	contentID = "22222222-2222-2222-2222-222222222222"
	courseID  = "33333333-3333-3333-3333-333333333333"
)

var completedAt = time.Date(2031, 5, 1, 10, 0, 0, 0, time.UTC)

func TestCompleteContentChecks(t *testing.T) {
	Convey("Given a service and a content item", t, func() {
		repo := allowedRepo(progressdomain.CompletedContent{CompletedAt: completedAt}, nil)
		access := grantAccess()
		activity := &mockActivity{}
		svc := newTestService(repo, access, activity)

		Convey("A missing or unpublished item is not found and the access check never runs", func() {
			repo.contentExists = func(context.Context, string) (bool, error) { return false, nil }
			access.hasAccessContent = nil

			_, err := svc.CompleteContent(context.Background(), userID, contentID)

			So(err, ShouldEqual, progressdomain.ErrContentNotFound)
		})

		Convey("A failing existence check is wrapped", func() {
			repo.contentExists = func(context.Context, string) (bool, error) { return false, testutil.ErrDBUnexpected }

			_, err := svc.CompleteContent(context.Background(), userID, contentID)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.CompleteContent")
		})

		Convey("A user without access is refused and nothing is written", func() {
			access.hasAccessContent = func(context.Context, string, string) (bool, error) { return false, nil }
			repo.lockUserProgress = nil

			_, err := svc.CompleteContent(context.Background(), userID, contentID)

			So(err, ShouldEqual, progressdomain.ErrNoAccess)
			So(activity.logged, ShouldBeEmpty)
		})

		Convey("A failing access check is wrapped", func() {
			access.hasAccessContent = func(context.Context, string, string) (bool, error) { return false, testutil.ErrDBUnexpected }

			_, err := svc.CompleteContent(context.Background(), userID, contentID)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
		})
	})
}

func TestCompleteContent(t *testing.T) {
	Convey("Given a user with access to a published content item", t, func() {
		changes := []progressdomain.CourseChange{
			{CourseID: courseID, Slug: "go-backend", ProgressPercent: 100, Status: progressdomain.StatusCompleted, JustCompleted: true},
			{CourseID: "44444444-4444-4444-4444-444444444444", Slug: "sql", ProgressPercent: 50, Status: progressdomain.StatusInProgress},
		}
		repo := allowedRepo(progressdomain.CompletedContent{CompletedAt: completedAt}, changes)
		activity := &mockActivity{}
		svc := newTestService(repo, grantAccess(), activity)

		Convey("The first completion returns the courses and logs the item and the course that just finished", func() {
			var written []string
			repo.completeContent = func(_ context.Context, user, content string) (progressdomain.CompletedContent, error) {
				written = append(written, user+":"+content)
				return progressdomain.CompletedContent{CompletedAt: completedAt}, nil
			}
			repo.recalculateCoursesByContent = func(_ context.Context, user, content string) ([]progressdomain.CourseChange, error) {
				written = append(written, user+":"+content)
				return changes, nil
			}

			result, err := svc.CompleteContent(context.Background(), userID, contentID)

			So(err, ShouldBeNil)
			So(written, ShouldResemble, []string{userID + ":" + contentID, userID + ":" + contentID})
			So(result.ContentItemID, ShouldEqual, contentID)
			So(result.Status, ShouldEqual, progressdomain.StatusCompleted)
			So(result.CompletedAt, ShouldEqual, completedAt)
			So(result.Courses, ShouldResemble, changes)
			So(activity.logged, ShouldResemble, []loggedActivity{
				{userID, "complete", "content", contentID},
				{userID, "complete", "course", courseID},
			})
		})

		Convey("Completing an item again logs the item no second time", func() {
			repo.completeContent = func(context.Context, string, string) (progressdomain.CompletedContent, error) {
				return progressdomain.CompletedContent{CompletedAt: completedAt, AlreadyCompleted: true}, nil
			}
			repo.recalculateCoursesByContent = func(context.Context, string, string) ([]progressdomain.CourseChange, error) {
				return []progressdomain.CourseChange{{CourseID: courseID, ProgressPercent: 50, Status: progressdomain.StatusInProgress}}, nil
			}

			result, err := svc.CompleteContent(context.Background(), userID, contentID)

			So(err, ShouldBeNil)
			So(result.Status, ShouldEqual, progressdomain.StatusCompleted)
			So(activity.logged, ShouldBeEmpty)
		})

		Convey("An item outside every accessible course returns an empty list, not null", func() {
			repo.recalculateCoursesByContent = func(context.Context, string, string) ([]progressdomain.CourseChange, error) { return nil, nil }

			result, err := svc.CompleteContent(context.Background(), userID, contentID)

			So(err, ShouldBeNil)
			So(result.Courses, ShouldNotBeNil)
			So(result.Courses, ShouldBeEmpty)
		})
	})
}

func TestCompleteContentFailures(t *testing.T) {
	Convey("Given a user with access to a published content item", t, func() {
		repo := allowedRepo(progressdomain.CompletedContent{CompletedAt: completedAt}, []progressdomain.CourseChange{
			{CourseID: courseID, ProgressPercent: 100, Status: progressdomain.StatusCompleted, JustCompleted: true},
		})
		activity := &mockActivity{}
		svc := newTestService(repo, grantAccess(), activity)

		Convey("A failing lock stops the completion", func() {
			repo.lockUserProgress = func(context.Context, string) error { return testutil.ErrDBUnexpected }

			_, err := svc.CompleteContent(context.Background(), userID, contentID)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "lock")
		})

		Convey("A failing write is wrapped", func() {
			repo.completeContent = func(context.Context, string, string) (progressdomain.CompletedContent, error) {
				return progressdomain.CompletedContent{}, testutil.ErrDBUnexpected
			}

			_, err := svc.CompleteContent(context.Background(), userID, contentID)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "complete")
		})

		Convey("A failing recalculation is wrapped", func() {
			repo.recalculateCoursesByContent = func(context.Context, string, string) ([]progressdomain.CourseChange, error) {
				return nil, testutil.ErrDBUnexpected
			}

			_, err := svc.CompleteContent(context.Background(), userID, contentID)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "recalculate")
		})

		Convey("A failing activity log fails the whole completion, so nothing is half done", func() {
			activity.err = testutil.ErrDBUnexpected

			_, err := svc.CompleteContent(context.Background(), userID, contentID)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "activity log")
		})
	})
}

func TestCompleteContentCourseLogFailure(t *testing.T) {
	Convey("Given an item that has already been logged and a course that just finished", t, func() {
		repo := allowedRepo(progressdomain.CompletedContent{CompletedAt: completedAt, AlreadyCompleted: true}, []progressdomain.CourseChange{
			{CourseID: courseID, Status: progressdomain.StatusCompleted, ProgressPercent: 100, JustCompleted: true},
		})
		activity := &mockActivity{err: testutil.ErrDBUnexpected}
		svc := newTestService(repo, grantAccess(), activity)

		Convey("A failing course log is wrapped too", func() {
			_, err := svc.CompleteContent(context.Background(), userID, contentID)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
		})
	})
}

func TestListMyCourses(t *testing.T) {
	Convey("Given a user with courses", t, func() {
		repo := &mockRepo{}
		svc := newTestService(repo, grantAccess(), &mockActivity{})
		params := pagination.NewParams(2, 10)

		Convey("The page and the total come from the repository for that user", func() {
			var gotUser string
			var gotParams pagination.Params
			repo.listUserCourses = func(_ context.Context, user string, p pagination.Params) ([]*progressdomain.CourseProgress, int, error) {
				gotUser, gotParams = user, p
				return []*progressdomain.CourseProgress{{CourseID: courseID, Slug: "go-backend"}}, 7, nil
			}

			courses, total, err := svc.ListMyCourses(context.Background(), userID, params)

			So(err, ShouldBeNil)
			So(courses, ShouldHaveLength, 1)
			So(total, ShouldEqual, 7)
			So(gotUser, ShouldEqual, userID)
			So(gotParams, ShouldResemble, params)
		})

		Convey("A failure is wrapped", func() {
			repo.listUserCourses = func(context.Context, string, pagination.Params) ([]*progressdomain.CourseProgress, int, error) {
				return nil, 0, testutil.ErrDBUnexpected
			}

			_, _, err := svc.ListMyCourses(context.Background(), userID, params)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.ListMyCourses")
		})
	})
}

func TestGetMyCourse(t *testing.T) {
	Convey("Given a course slug", t, func() {
		repo := &mockRepo{}
		svc := newTestService(repo, grantAccess(), &mockActivity{})

		Convey("A course the user cannot see is not found", func() {
			repo.getUserCourse = func(context.Context, string, string) (*progressdomain.CourseDetail, error) {
				return nil, apperrors.ErrNotFound
			}

			_, err := svc.GetMyCourse(context.Background(), userID, "go-backend")

			So(err, ShouldEqual, progressdomain.ErrCourseNotFound)
		})

		Convey("Any other failure is wrapped", func() {
			repo.getUserCourse = func(context.Context, string, string) (*progressdomain.CourseDetail, error) {
				return nil, testutil.ErrDBUnexpected
			}

			_, err := svc.GetMyCourse(context.Background(), userID, "go-backend")

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
		})

		Convey("A course without items has an empty item list, not null", func() {
			repo.getUserCourse = func(context.Context, string, string) (*progressdomain.CourseDetail, error) {
				return &progressdomain.CourseDetail{CourseProgress: progressdomain.CourseProgress{Slug: "go-backend"}}, nil
			}

			course, err := svc.GetMyCourse(context.Background(), userID, "go-backend")

			So(err, ShouldBeNil)
			So(course.Items, ShouldNotBeNil)
			So(course.Items, ShouldBeEmpty)
		})
	})
}

func TestGetUserProgress(t *testing.T) {
	Convey("Given an admin looking at a user", t, func() {
		repo := &mockRepo{
			userExists: func(context.Context, string) (bool, error) { return true, nil },
			listUserCourses: func(context.Context, string, pagination.Params) ([]*progressdomain.CourseProgress, int, error) {
				return []*progressdomain.CourseProgress{{CourseID: courseID, Slug: "go-backend"}, {CourseID: "other", Slug: "empty"}}, 2, nil
			},
			getCourseItems: func(_ context.Context, _ string, _ []string) (map[string][]progressdomain.ItemProgress, error) {
				return map[string][]progressdomain.ItemProgress{courseID: {{ContentItemID: contentID, Status: progressdomain.StatusCompleted}}}, nil
			},
		}
		svc := newTestService(repo, grantAccess(), &mockActivity{})
		params := pagination.NewParams(1, 20)

		Convey("Every course carries its items, and a course without items an empty list", func() {
			details, total, err := svc.GetUserProgress(context.Background(), userID, params)

			So(err, ShouldBeNil)
			So(total, ShouldEqual, 2)
			So(details, ShouldHaveLength, 2)
			So(details[0].Items, ShouldHaveLength, 1)
			So(details[1].Items, ShouldNotBeNil)
			So(details[1].Items, ShouldBeEmpty)
		})

		Convey("An unknown user is not found", func() {
			repo.userExists = func(context.Context, string) (bool, error) { return false, nil }

			_, _, err := svc.GetUserProgress(context.Background(), userID, params)

			So(err, ShouldEqual, progressdomain.ErrUserNotFound)
		})

		Convey("A failing item load is wrapped", func() {
			repo.getCourseItems = func(context.Context, string, []string) (map[string][]progressdomain.ItemProgress, error) {
				return nil, testutil.ErrDBUnexpected
			}

			_, _, err := svc.GetUserProgress(context.Background(), userID, params)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "items")
		})
	})
}

func TestGetUserProgressFailures(t *testing.T) {
	Convey("Given an admin looking at a user", t, func() {
		repo := &mockRepo{
			userExists: func(context.Context, string) (bool, error) { return true, nil },
			listUserCourses: func(context.Context, string, pagination.Params) ([]*progressdomain.CourseProgress, int, error) {
				return nil, 0, testutil.ErrDBUnexpected
			},
		}
		svc := newTestService(repo, grantAccess(), &mockActivity{})
		params := pagination.NewParams(1, 20)

		Convey("A failing user check is wrapped", func() {
			repo.userExists = func(context.Context, string) (bool, error) { return false, testutil.ErrDBUnexpected }

			_, _, err := svc.GetUserProgress(context.Background(), userID, params)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "user")
		})

		Convey("A failing course list is wrapped", func() {
			_, _, err := svc.GetUserProgress(context.Background(), userID, params)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "courses")
		})
	})
}
