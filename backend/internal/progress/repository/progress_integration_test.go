//go:build integration

package progressrepository

import (
	"context"
	"testing"
	"time"

	progressdomain "learnflow_backend/internal/progress/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/repository"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

func newIntegrationRepo(tx pgx.Tx) *Repository {
	return &Repository{repository.BaseRepository{DB: tx}}
}

// insertPublishedItem stores a published content item.
func insertPublishedItem(ctx context.Context, t *testing.T, tx pgx.Tx) string {
	t.Helper()

	id := testutil.InsertTestContentItem(t, tx)
	_, err := tx.Exec(ctx, `UPDATE content_items SET status = 'published', published_at = now(), published_by_user_id = created_by_user_id WHERE id = $1`, id)
	So(err, ShouldBeNil)

	return id
}

// courseFixture is a course the user can access, holding two required items and one optional.
type courseFixture struct {
	userID, courseID         string
	required1, required2, op string
}

func newCourseFixture(ctx context.Context, t *testing.T, tx pgx.Tx) courseFixture {
	t.Helper()

	f := courseFixture{userID: testutil.InsertRandomTestUser(t, tx), courseID: testutil.InsertTestCourse(t, tx)}
	f.required1, f.required2, f.op = insertPublishedItem(ctx, t, tx), insertPublishedItem(ctx, t, tx), insertPublishedItem(ctx, t, tx)
	testutil.LinkContentItemToCourse(t, tx, f.courseID, f.required1, 1, true)
	testutil.LinkContentItemToCourse(t, tx, f.courseID, f.required2, 2, true)
	testutil.LinkContentItemToCourse(t, tx, f.courseID, f.op, 3, false)
	testutil.GrantCourseAccess(t, tx, f.userID, f.courseID, testutil.AccessGrant{})

	return f
}

// complete marks an item completed and recalculates, as the service does in one transaction.
func complete(ctx context.Context, repo *Repository, userID, contentID string) (progressdomain.CompletedContent, []progressdomain.CourseChange) {
	done, err := repo.CompleteContent(ctx, userID, contentID)
	So(err, ShouldBeNil)
	changes, err := repo.RecalculateCourses(ctx, userID, contentID)
	So(err, ShouldBeNil)

	return done, changes
}

func TestCompleteAndRecalculate_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a course with two required items and one optional, and a user with access", t, func() {
		Convey("Completing required items moves the percent and finishes the course exactly once", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo, f := newIntegrationRepo(tx), newCourseFixture(ctx, t, tx)

				first, changes := complete(ctx, repo, f.userID, f.required1)
				So(first.AlreadyCompleted, ShouldBeFalse)
				So(changes, ShouldResemble, []progressdomain.CourseChange{{CourseID: f.courseID, Slug: changes[0].Slug, ProgressPercent: 50, Status: progressdomain.StatusInProgress}})

				_, changes = complete(ctx, repo, f.userID, f.required2)
				So(changes, ShouldHaveLength, 1)
				So(changes[0].ProgressPercent, ShouldEqual, 100)
				So(changes[0].Status, ShouldEqual, progressdomain.StatusCompleted)
				So(changes[0].JustCompleted, ShouldBeTrue)

				_, changes = complete(ctx, repo, f.userID, f.required2)
				So(changes[0].JustCompleted, ShouldBeFalse)
				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM user_course_progress WHERE user_id = $1 AND status = 'completed' AND completed_at IS NOT NULL`, f.userID), ShouldEqual, 1)
			})
		})

		Convey("Completing an item again keeps the first completion time and reports it as already completed", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo, f := newIntegrationRepo(tx), newCourseFixture(ctx, t, tx)

				first, _ := complete(ctx, repo, f.userID, f.required1)
				_, err := tx.Exec(ctx, `UPDATE user_content_progress SET completed_at = completed_at + interval '1 hour' WHERE user_id = $1`, f.userID)
				So(err, ShouldBeNil)
				again, _ := complete(ctx, repo, f.userID, f.required1)

				So(again.AlreadyCompleted, ShouldBeTrue)
				So(again.CompletedAt.After(first.CompletedAt), ShouldBeTrue)
				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM user_content_progress WHERE user_id = $1`, f.userID), ShouldEqual, 1)
			})
		})

		Convey("An optional item is stored but does not move the percent", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo, f := newIntegrationRepo(tx), newCourseFixture(ctx, t, tx)

				complete(ctx, repo, f.userID, f.required1)
				_, changes := complete(ctx, repo, f.userID, f.op)

				So(changes[0].ProgressPercent, ShouldEqual, 50)
				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM user_content_progress WHERE user_id = $1 AND status = 'completed'`, f.userID), ShouldEqual, 2)
			})
		})

		Convey("An item shared by two courses updates both", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo, f := newIntegrationRepo(tx), newCourseFixture(ctx, t, tx)
				other := testutil.InsertTestCourse(t, tx)
				testutil.LinkContentItemToCourse(t, tx, other, f.required1, 1, true)
				testutil.GrantCourseAccess(t, tx, f.userID, other, testutil.AccessGrant{})

				_, changes := complete(ctx, repo, f.userID, f.required1)

				So(changes, ShouldHaveLength, 2)
				byCourse := map[string]progressdomain.CourseChange{changes[0].CourseID: changes[0], changes[1].CourseID: changes[1]}
				So(byCourse[f.courseID].ProgressPercent, ShouldEqual, 50)
				So(byCourse[other].ProgressPercent, ShouldEqual, 100)
				So(byCourse[other].JustCompleted, ShouldBeTrue)
			})
		})
	})
}

func TestRecalculateScope_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a user and a published item", t, func() {
		Convey("A course without required items stays at 0% and not started", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				userID, courseID, item := testutil.InsertRandomTestUser(t, tx), testutil.InsertTestCourse(t, tx), insertPublishedItem(ctx, t, tx)
				testutil.LinkContentItemToCourse(t, tx, courseID, item, 1, false)
				testutil.GrantCourseAccess(t, tx, userID, courseID, testutil.AccessGrant{})

				_, changes := complete(ctx, repo, userID, item)

				So(changes, ShouldHaveLength, 1)
				So(changes[0].ProgressPercent, ShouldEqual, 0)
				So(changes[0].Status, ShouldEqual, progressdomain.StatusNotStarted)
				So(changes[0].JustCompleted, ShouldBeFalse)
			})
		})

		Convey("An item reached through direct access only creates no course progress", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				userID, courseID, item := testutil.InsertRandomTestUser(t, tx), testutil.InsertTestCourse(t, tx), insertPublishedItem(ctx, t, tx)
				testutil.LinkContentItemToCourse(t, tx, courseID, item, 1, true)
				testutil.GrantContentAccess(t, tx, userID, item, testutil.AccessGrant{})

				_, changes := complete(ctx, repo, userID, item)

				So(changes, ShouldBeEmpty)
				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM user_course_progress WHERE user_id = $1`, userID), ShouldEqual, 0)
			})
		})

		Convey("A revoked course access is not counted", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				userID, courseID, item := testutil.InsertRandomTestUser(t, tx), testutil.InsertTestCourse(t, tx), insertPublishedItem(ctx, t, tx)
				testutil.LinkContentItemToCourse(t, tx, courseID, item, 1, true)
				testutil.GrantCourseAccess(t, tx, userID, courseID, testutil.AccessGrant{Status: "revoked"})

				_, changes := complete(ctx, repo, userID, item)

				So(changes, ShouldBeEmpty)
			})
		})

		Convey("A draft item of the course is not counted as required", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo, f := newIntegrationRepo(tx), newCourseFixture(ctx, t, tx)
				draft := testutil.InsertTestContentItem(t, tx)
				testutil.LinkContentItemToCourse(t, tx, f.courseID, draft, 4, true)

				complete(ctx, repo, f.userID, f.required1)
				_, changes := complete(ctx, repo, f.userID, f.required2)

				So(changes[0].ProgressPercent, ShouldEqual, 100)
			})
		})
	})
}

func TestExistence_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given content items and users in several states", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			repo := newIntegrationRepo(tx)
			published := insertPublishedItem(ctx, t, tx)
			draft := testutil.InsertTestContentItem(t, tx)
			deleted := insertPublishedItem(ctx, t, tx)
			_, err := tx.Exec(ctx, `UPDATE content_items SET deleted_at = now(), deleted_by_user_id = created_by_user_id WHERE id = $1`, deleted)
			So(err, ShouldBeNil)

			Convey("Only a published, not deleted item exists for completion", func() {
				for id, want := range map[string]bool{published: true, draft: false, deleted: false} {
					got, err := repo.ContentExists(ctx, id)
					So(err, ShouldBeNil)
					So(got, ShouldEqual, want)
				}
			})

			Convey("A user exists until deleted", func() {
				live, gone := testutil.InsertRandomTestUser(t, tx), testutil.InsertRandomTestUser(t, tx)
				_, err := tx.Exec(ctx, `UPDATE users SET deleted_at = now() WHERE id = $1`, gone)
				So(err, ShouldBeNil)

				got, err := repo.UserExists(ctx, live)
				So(err, ShouldBeNil)
				So(got, ShouldBeTrue)
				got, err = repo.UserExists(ctx, gone)
				So(err, ShouldBeNil)
				So(got, ShouldBeFalse)
			})
		})
	})
}

func TestReadModel_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a user with progress in one course and no progress in another", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			repo, f := newIntegrationRepo(tx), newCourseFixture(ctx, t, tx)
			untouched := testutil.InsertTestCourse(t, tx)
			testutil.GrantCourseAccess(t, tx, f.userID, untouched, testutil.AccessGrant{})
			expired := testutil.InsertTestCourse(t, tx)
			past := time.Now().Add(-48 * time.Hour)
			granted, expires := past, past.Add(time.Hour)
			testutil.GrantCourseAccess(t, tx, f.userID, expired, testutil.AccessGrant{CreatedAt: &past, GrantedAt: &granted, ExpiresAt: &expires})
			complete(ctx, repo, f.userID, f.required1)

			Convey("The list shows active courses only, the one with progress first, with its percent", func() {
				courses, total, err := repo.ListUserCourses(ctx, f.userID, pagination.NewParams(1, 20))

				So(err, ShouldBeNil)
				So(total, ShouldEqual, 2)
				So(courses, ShouldHaveLength, 2)
				So(courses[0].CourseID, ShouldEqual, f.courseID)
				So(courses[0].ProgressPercent, ShouldEqual, 50)
				So(courses[0].Status, ShouldEqual, progressdomain.StatusInProgress)
				So(courses[0].LastInteractedAt, ShouldNotBeNil)
				So(courses[1].CourseID, ShouldEqual, untouched)
				So(courses[1].ProgressPercent, ShouldEqual, 0)
				So(courses[1].Status, ShouldEqual, progressdomain.StatusNotStarted)
			})

			Convey("Pagination cuts the page but the total stays", func() {
				courses, total, err := repo.ListUserCourses(ctx, f.userID, pagination.NewParams(2, 1))

				So(err, ShouldBeNil)
				So(total, ShouldEqual, 2)
				So(courses, ShouldHaveLength, 1)
				So(courses[0].CourseID, ShouldEqual, untouched)
			})

			Convey("A course lists its items in order with the state of each", func() {
				var slug string
				So(tx.QueryRow(ctx, `SELECT slug FROM courses WHERE id = $1`, f.courseID).Scan(&slug), ShouldBeNil)

				course, err := repo.GetUserCourse(ctx, f.userID, slug)

				So(err, ShouldBeNil)
				So(course.ProgressPercent, ShouldEqual, 50)
				So(course.Items, ShouldHaveLength, 3)
				So(course.Items[0].ContentItemID, ShouldEqual, f.required1)
				So(course.Items[0].Status, ShouldEqual, progressdomain.StatusCompleted)
				So(course.Items[0].CompletedAt, ShouldNotBeNil)
				So(course.Items[1].Status, ShouldEqual, progressdomain.StatusNotStarted)
				So(course.Items[2].IsRequired, ShouldBeFalse)
			})

			Convey("A course the user has no access to is not found", func() {
				var slug string
				So(tx.QueryRow(ctx, `SELECT slug FROM courses WHERE id = $1`, expired).Scan(&slug), ShouldBeNil)

				_, err := repo.GetUserCourse(ctx, f.userID, slug)

				So(err, ShouldNotBeNil)
			})

			Convey("GetCourseItems returns the items of several courses at once", func() {
				items, err := repo.GetCourseItems(ctx, f.userID, []string{f.courseID, untouched})

				So(err, ShouldBeNil)
				So(items[f.courseID], ShouldHaveLength, 3)
				So(items[untouched], ShouldBeEmpty)
			})
		})
	})
}
