//go:build integration

package progressservice

import (
	"context"
	"sync"
	"testing"

	"learnflow_backend/internal/access"
	activityrepository "learnflow_backend/internal/activity/repository"
	contentrepository "learnflow_backend/internal/content/repository"
	"learnflow_backend/internal/infrastructure/db"
	progressdomain "learnflow_backend/internal/progress/domain"
	progressrepository "learnflow_backend/internal/progress/repository"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5/pgxpool"
	. "github.com/smartystreets/goconvey/convey"
)

// committedFixture is one user with access to a course of published required items; every row is committed and removed on cleanup.
type committedFixture struct {
	pool     *pgxpool.Pool
	svc      *Service
	userID   string
	courseID string
	items    []string
}

func newCommittedFixture(t *testing.T, itemCount int) *committedFixture {
	t.Helper()

	pool := testutil.NewTestPool(t)
	f := &committedFixture{
		pool:     pool,
		svc:      New(progressrepository.NewRepository(pool), contentrepository.NewRepository(pool), access.New(pool), activityrepository.NewRepository(pool), db.NewTransactor(pool)),
		userID:   testutil.InsertTestUser(t, pool, testutil.RandomTestEmail(t, "progress-user")),
		courseID: testutil.InsertTestCourse(t, pool),
	}
	t.Cleanup(func() { f.cleanup(t) })

	for position := 1; position <= itemCount; position++ {
		f.items = append(f.items, f.newPublishedItem(t))
		testutil.LinkContentItemToCourse(t, pool, f.courseID, f.items[position-1], position, true)
	}
	testutil.GrantCourseAccess(t, pool, f.userID, f.courseID, testutil.AccessGrant{})

	return f
}

func (f *committedFixture) newPublishedItem(t *testing.T) string {
	t.Helper()

	id := testutil.InsertTestContentItem(t, f.pool)
	_, err := f.pool.Exec(context.Background(), `UPDATE content_items SET status = 'published', published_at = now(), published_by_user_id = created_by_user_id WHERE id = $1`, id)
	So(err, ShouldBeNil)

	return id
}

func (f *committedFixture) cleanup(t *testing.T) {
	ctx := context.Background()
	owners := []string{f.userID}
	for _, query := range []struct {
		sql string
		arg any
	}{
		{`SELECT created_by_user_id FROM courses WHERE id = $1`, f.courseID},
		{`SELECT created_by_user_id FROM content_items WHERE id = ANY($1)`, f.items},
	} {
		rows, err := f.pool.Query(ctx, query.sql, query.arg)
		if err != nil {
			t.Logf("cleanup: %v", err)
			continue
		}
		for rows.Next() {
			var owner string
			if err = rows.Scan(&owner); err == nil {
				owners = append(owners, owner)
			}
		}
		rows.Close()
	}

	for _, stmt := range []struct {
		sql string
		arg any
	}{
		{`DELETE FROM activity_log WHERE user_id = $1`, f.userID},
		{`DELETE FROM user_content_progress WHERE user_id = $1`, f.userID},
		{`DELETE FROM user_course_progress WHERE user_id = $1`, f.userID},
		{`DELETE FROM user_course_access WHERE user_id = $1`, f.userID},
		{`DELETE FROM course_content_items WHERE course_id = $1`, f.courseID},
		{`DELETE FROM content_items WHERE id = ANY($1)`, f.items},
		{`DELETE FROM courses WHERE id = $1`, f.courseID},
		{`DELETE FROM users WHERE id = ANY($1)`, owners},
	} {
		if _, err := f.pool.Exec(ctx, stmt.sql, stmt.arg); err != nil {
			t.Logf("cleanup: %v", err)
		}
	}
}

func (f *committedFixture) activityCount(t *testing.T, resourceType, resourceID string) int {
	return testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM activity_log WHERE user_id = $1 AND event_type = 'complete' AND resource_type = $2 AND resource_id = $3`, f.userID, resourceType, resourceID)
}

func TestCompleteContent_Integration(t *testing.T) {
	Convey("Given a committed course of two required items and a real transactor", t, func() {
		f := newCommittedFixture(t, 2)
		ctx := context.Background()

		Convey("Completing both items finishes the course, and every completion is logged once", func() {
			first, err := f.svc.CompleteContent(ctx, f.userID, f.items[0])
			So(err, ShouldBeNil)
			So(first.Courses, ShouldHaveLength, 1)
			So(first.Courses[0].ProgressPercent, ShouldEqual, 50)

			second, err := f.svc.CompleteContent(ctx, f.userID, f.items[1])
			So(err, ShouldBeNil)
			So(second.Courses[0].Status, ShouldEqual, progressdomain.StatusCompleted)

			_, err = f.svc.CompleteContent(ctx, f.userID, f.items[1])
			So(err, ShouldBeNil)

			So(f.activityCount(t, "content", f.items[0]), ShouldEqual, 1)
			So(f.activityCount(t, "content", f.items[1]), ShouldEqual, 1)
			So(f.activityCount(t, "course", f.courseID), ShouldEqual, 1)

			courses, total, err := f.svc.ListMyCourses(ctx, f.userID, testPage())
			So(err, ShouldBeNil)
			So(total, ShouldEqual, 1)
			So(courses[0].Status, ShouldEqual, progressdomain.StatusCompleted)
		})

		Convey("A user without access gets nothing stored", func() {
			stranger := testutil.InsertTestUser(t, f.pool, testutil.RandomTestEmail(t, "progress-stranger"))
			testutil.CleanupExec(t, f.pool, `DELETE FROM users WHERE id = $1`, stranger)

			_, err := f.svc.CompleteContent(ctx, stranger, f.items[0])

			So(err, ShouldEqual, progressdomain.ErrNoAccess)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM user_content_progress WHERE user_id = $1`, stranger), ShouldEqual, 0)
		})

		Convey("The percent follows the course as it is now, without another completion", func() {
			_, err := f.svc.CompleteContent(ctx, f.userID, f.items[0])
			So(err, ShouldBeNil)
			slug := ""
			So(f.pool.QueryRow(ctx, `SELECT slug FROM courses WHERE id = $1`, f.courseID).Scan(&slug), ShouldBeNil)
			_, err = f.pool.Exec(ctx, `DELETE FROM user_course_progress WHERE user_id = $1`, f.userID)
			So(err, ShouldBeNil)

			course, err := f.svc.GetMyCourse(ctx, f.userID, slug)
			So(err, ShouldBeNil)
			So(course.ProgressPercent, ShouldEqual, 50)
			So(course.Status, ShouldEqual, progressdomain.StatusInProgress)

			_, err = f.pool.Exec(ctx, `UPDATE content_items SET status = 'archived' WHERE id = $1`, f.items[1])
			So(err, ShouldBeNil)
			course, err = f.svc.GetMyCourse(ctx, f.userID, slug)
			So(err, ShouldBeNil)
			So(course.ProgressPercent, ShouldEqual, 100)
			So(course.Status, ShouldEqual, progressdomain.StatusCompleted)
		})

		Convey("A draft item is not found", func() {
			draft := testutil.InsertTestContentItem(t, f.pool)
			var author string
			So(f.pool.QueryRow(ctx, `SELECT created_by_user_id FROM content_items WHERE id = $1`, draft).Scan(&author), ShouldBeNil)
			testutil.CleanupExec(t, f.pool, `DELETE FROM users WHERE id = $1`, author)
			testutil.CleanupExec(t, f.pool, `DELETE FROM content_items WHERE id = $1`, draft) // cleanups run last-in first-out

			_, err := f.svc.CompleteContent(ctx, f.userID, draft)

			So(err, ShouldEqual, progressdomain.ErrContentNotFound)
		})
	})
}

func TestCompleteContentConcurrently_Integration(t *testing.T) {
	const itemCount = 8

	Convey("Given a committed course of several required items", t, func() {
		f := newCommittedFixture(t, itemCount)

		Convey("Completing every item at the same time still ends at 100% and finishes the course once", func() {
			var wg sync.WaitGroup
			errs := make([]error, itemCount)
			start := make(chan struct{})
			for i, item := range f.items {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					_, errs[i] = f.svc.CompleteContent(context.Background(), f.userID, item)
				}()
			}
			close(start)
			wg.Wait()

			for _, err := range errs {
				So(err, ShouldBeNil)
			}
			var percent int
			var status string
			So(f.pool.QueryRow(context.Background(), `SELECT progress_percent, status FROM user_course_progress WHERE user_id = $1 AND course_id = $2`, f.userID, f.courseID).Scan(&percent, &status), ShouldBeNil)
			So(percent, ShouldEqual, 100)
			So(status, ShouldEqual, "completed")
			So(f.activityCount(t, "course", f.courseID), ShouldEqual, 1)
		})
	})
}

func testPage() pagination.Params { return pagination.NewParams(1, 20) }

func TestSyncCourseCompletion_Integration(t *testing.T) {
	Convey("Given a user who finished every item before the course was granted", t, func() {
		f := newCommittedFixture(t, 2)
		ctx := context.Background()
		for _, item := range f.items {
			_, err := f.pool.Exec(ctx, `INSERT INTO user_content_progress (user_id, content_item_id, status, progress_percent, started_at, completed_at)
				VALUES ($1, $2, 'completed', 100, now(), now())`, f.userID, item)
			So(err, ShouldBeNil)
		}
		sync := func() error {
			return f.svc.transactor.InTransaction(ctx, func(ctx context.Context) error {
				return f.svc.SyncCourseCompletion(ctx, f.userID, f.courseID)
			})
		}

		Convey("A course that is not fully done gets no progress row and no event", func() {
			_, err := f.pool.Exec(ctx, `DELETE FROM user_content_progress WHERE user_id = $1 AND content_item_id = $2`, f.userID, f.items[1])
			So(err, ShouldBeNil)

			So(sync(), ShouldBeNil)

			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM user_course_progress WHERE user_id = $1`, f.userID), ShouldEqual, 0)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM activity_log WHERE user_id = $1`, f.userID), ShouldEqual, 0)
		})

		Convey("The completion is recorded once, however often it is checked", func() {
			So(sync(), ShouldBeNil)
			So(sync(), ShouldBeNil)

			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM activity_log WHERE user_id = $1 AND resource_type = 'course' AND event_type = 'complete'`, f.userID), ShouldEqual, 1)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM user_course_progress WHERE user_id = $1 AND status = 'completed'`, f.userID), ShouldEqual, 1)
		})
	})
}
