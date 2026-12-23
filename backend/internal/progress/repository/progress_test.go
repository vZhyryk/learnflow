package progressrepository

import (
	"context"
	"testing"
	"time"

	progressdomain "learnflow_backend/internal/progress/domain"
	apperrors "learnflow_backend/internal/shared/errors"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

func TestExists(t *testing.T) {
	Convey("Given a repository whose existence queries return a flag", t, func() {
		var found bool
		var scanErr error
		var gotArgs []any
		repo := newTestRepo(&testutil.MockQueryRunner{
			QueryRowFn: func(_ context.Context, _ string, args ...any) pgx.Row {
				gotArgs = args
				return &testutil.MockRow{ScanFn: func(dest ...any) error {
					*testutil.CastBool(dest[0], 0) = found
					return scanErr
				}}
			},
		})

		Convey("ContentExists passes the id and returns the flag", func() {
			found = true
			got, err := repo.ContentExists(context.Background(), "content-1")

			So(err, ShouldBeNil)
			So(got, ShouldBeTrue)
			So(gotArgs, ShouldResemble, []any{"content-1"})
		})

		Convey("UserExists returns false when there is no such user", func() {
			got, err := repo.UserExists(context.Background(), testUserID)

			So(err, ShouldBeNil)
			So(got, ShouldBeFalse)
		})

		Convey("A failing query is wrapped with the method name", func() {
			scanErr = testutil.ErrDBUnexpected

			_, err := repo.ContentExists(context.Background(), "content-1")
			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "repository.ContentExists")

			_, err = repo.UserExists(context.Background(), testUserID)
			So(err.Error(), ShouldContainSubstring, "repository.UserExists")
		})
	})
}

func TestLockUserProgress(t *testing.T) {
	Convey("Given a repository", t, func() {
		var scanErr error
		var gotArgs []any
		repo := newTestRepo(&testutil.MockQueryRunner{
			QueryRowFn: func(_ context.Context, _ string, args ...any) pgx.Row {
				gotArgs = args
				return &testutil.MockRow{ScanFn: func(...any) error { return scanErr }}
			},
		})

		Convey("The lock is taken for the user", func() {
			So(repo.LockUserProgress(context.Background(), testUserID), ShouldBeNil)
			So(gotArgs, ShouldResemble, []any{testUserID})
		})

		Convey("A failure is wrapped", func() {
			scanErr = testutil.ErrDBUnexpected

			err := repo.LockUserProgress(context.Background(), testUserID)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "repository.LockUserProgress")
		})
	})
}

func TestCompleteContent(t *testing.T) {
	Convey("Given a repository", t, func() {
		completedAt := time.Date(2031, 5, 1, 10, 0, 0, 0, time.UTC)
		var scanErr error
		var gotArgs []any
		repo := newTestRepo(&testutil.MockQueryRunner{
			QueryRowFn: func(_ context.Context, _ string, args ...any) pgx.Row {
				gotArgs = args
				return &testutil.MockRow{ScanFn: func(dest ...any) error {
					*testutil.CastTime(dest[0], 0) = completedAt
					*testutil.CastBool(dest[1], 1) = true
					return scanErr
				}}
			},
		})

		Convey("The completion time and the already-completed flag come back, with the user and the item as arguments", func() {
			done, err := repo.CompleteContent(context.Background(), testUserID, "content-1")

			So(err, ShouldBeNil)
			So(done, ShouldResemble, progressdomain.CompletedContent{CompletedAt: completedAt, AlreadyCompleted: true})
			So(gotArgs, ShouldResemble, []any{testUserID, "content-1"})
		})

		Convey("A failure is wrapped", func() {
			scanErr = testutil.ErrDBUnexpected

			_, err := repo.CompleteContent(context.Background(), testUserID, "content-1")

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "repository.CompleteContent")
		})
	})
}

func TestRecalculateCourses(t *testing.T) {
	testutil.TestListMethod(t, "RecalculateCourses",
		func(runner *testutil.MockQueryRunner) func(context.Context, pagination.Params) ([]progressdomain.CourseChange, error) {
			repo := newTestRepo(runner)
			return func(ctx context.Context, _ pagination.Params) ([]progressdomain.CourseChange, error) {
				return repo.RecalculateCourses(ctx, testUserID, "content-1")
			}
		}, fakeChange, fakeChangeScan)
}

func TestListUserCourses(t *testing.T) {
	testutil.TestCountListMethodWithStringArg(t, "ListUserCourses",
		func(runner *testutil.MockQueryRunner) func(context.Context, pagination.Params, string) ([]*progressdomain.CourseProgress, int, error) {
			repo := newTestRepo(runner)
			return func(ctx context.Context, params pagination.Params, userID string) ([]*progressdomain.CourseProgress, int, error) {
				return repo.ListUserCourses(ctx, userID, params)
			}
		}, fakeCourse, fakeCourseScan)
}

func TestGetCourseItems(t *testing.T) {
	Convey("Given a repository", t, func() {
		var rows *testutil.MockRows
		var queryErr error
		var gotArgs []any
		repo := newTestRepo(&testutil.MockQueryRunner{
			QueryFn: func(_ context.Context, _ string, args ...any) (pgx.Rows, error) {
				gotArgs = args
				return rows, queryErr
			},
		})
		call := func() (map[string][]progressdomain.ItemProgress, error) {
			return repo.GetCourseItems(context.Background(), testUserID, []string{"c1", "c2"})
		}

		Convey("When the query fails", func() {
			queryErr = testutil.ErrDBUnexpected

			_, err := call()

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "repository.GetCourseItems")
		})

		Convey("When a row fails to scan", func() {
			rows = &testutil.MockRows{Rows: []*testutil.MockRow{{ScanFn: func(...any) error { return testutil.ErrDBUnexpected }}}}

			_, err := call()

			So(err.Error(), ShouldContainSubstring, "scan")
		})

		Convey("When rows.Err() reports a failure after iteration", func() {
			rows = &testutil.MockRows{RowsErr: testutil.ErrDBUnexpected}

			_, err := call()

			So(err.Error(), ShouldContainSubstring, "rows")
		})

		Convey("Items are grouped by course in the order of the rows", func() {
			done := time.Date(2031, 5, 1, 10, 0, 0, 0, time.UTC)
			first := courseItem{courseID: "c1", item: progressdomain.ItemProgress{ContentItemID: "i1", Title: "One", Position: 1, IsRequired: true, Status: progressdomain.StatusCompleted, CompletedAt: &done}}
			second := courseItem{courseID: "c1", item: progressdomain.ItemProgress{ContentItemID: "i2", Title: "Two", Position: 2, Status: progressdomain.StatusNotStarted}}
			third := courseItem{courseID: "c2", item: progressdomain.ItemProgress{ContentItemID: "i3", Title: "Three", Position: 1, IsRequired: true, Status: progressdomain.StatusNotStarted}}
			rows = &testutil.MockRows{Rows: []*testutil.MockRow{{ScanFn: fakeItemScan(first)}, {ScanFn: fakeItemScan(second)}, {ScanFn: fakeItemScan(third)}}}

			got, err := call()

			So(err, ShouldBeNil)
			So(got["c1"], ShouldResemble, []progressdomain.ItemProgress{first.item, second.item})
			So(got["c2"], ShouldResemble, []progressdomain.ItemProgress{third.item})
			So(gotArgs, ShouldResemble, []any{testUserID, []string{"c1", "c2"}})
		})
	})
}

func TestGetUserCourse(t *testing.T) {
	Convey("Given a repository", t, func() {
		course := fakeCourse(1)
		course.CourseID = testCourseID
		var rowErr, queryErr error
		var rows *testutil.MockRows
		repo := newTestRepo(&testutil.MockQueryRunner{
			QueryRowFn: func(context.Context, string, ...any) pgx.Row {
				if rowErr != nil {
					return &testutil.MockRow{ScanFn: func(...any) error { return rowErr }}
				}
				return &testutil.MockRow{ScanFn: fakeCourseScan(course)}
			},
			QueryFn: func(context.Context, string, ...any) (pgx.Rows, error) { return rows, queryErr },
		})
		item := courseItem{courseID: testCourseID, item: progressdomain.ItemProgress{ContentItemID: "i1", Title: "One", Position: 1, IsRequired: true, Status: progressdomain.StatusNotStarted}}
		rows = &testutil.MockRows{Rows: []*testutil.MockRow{{ScanFn: fakeItemScan(item)}}}

		Convey("A course the user can see comes with its items", func() {
			got, err := repo.GetUserCourse(context.Background(), testUserID, "slug-1")

			So(err, ShouldBeNil)
			So(got.CourseProgress, ShouldResemble, *course)
			So(got.Items, ShouldResemble, []progressdomain.ItemProgress{item.item})
		})

		Convey("No row means the course is not found", func() {
			rowErr = pgx.ErrNoRows

			_, err := repo.GetUserCourse(context.Background(), testUserID, "slug-1")

			So(err, ShouldEqual, apperrors.ErrNotFound)
		})

		Convey("Another scan failure is wrapped", func() {
			rowErr = testutil.ErrDBUnexpected

			_, err := repo.GetUserCourse(context.Background(), testUserID, "slug-1")

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "repository.GetUserCourse")
		})

		Convey("A failing item query is returned", func() {
			queryErr = testutil.ErrDBUnexpected

			_, err := repo.GetUserCourse(context.Background(), testUserID, "slug-1")

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
		})
	})
}
