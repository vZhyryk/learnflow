package progressrepository

import (
	"strconv"
	"time"

	progressdomain "learnflow_backend/internal/progress/domain"
	"learnflow_backend/internal/shared/repository"
	"learnflow_backend/internal/shared/testutil"
)

func newTestRepo(runner *testutil.MockQueryRunner) *Repository {
	return &Repository{repository.BaseRepository{DB: runner}}
}

const (
	testUserID   = "11111111-1111-1111-1111-111111111111"
	testCourseID = "33333333-3333-3333-3333-333333333333"
)

func fakeCourse(n int) *progressdomain.CourseProgress {
	thumb := "https://example.com/" + strconv.Itoa(n) + ".png"
	seen := time.Date(2031, 5, 1, 10, 0, 0, 0, time.UTC)

	return &progressdomain.CourseProgress{
		CourseID:         "course-" + strconv.Itoa(n),
		Slug:             "slug-" + strconv.Itoa(n),
		Title:            "Course " + strconv.Itoa(n),
		ThumbnailURL:     &thumb,
		ProgressPercent:  n * 10,
		Status:           progressdomain.StatusInProgress,
		LastInteractedAt: &seen,
	}
}

// fakeCourseScan simulates rows.Scan filling a course in the column order of the course SELECT, matching scanCourseProgress.
func fakeCourseScan(course *progressdomain.CourseProgress) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[0], 0) = course.CourseID
		*testutil.CastStr(dest[1], 1) = course.Slug
		*testutil.CastStr(dest[2], 2) = course.Title
		*testutil.CastPtrStr(dest[3], 3) = course.ThumbnailURL
		*testutil.CastInt(dest[4], 4) = course.ProgressPercent
		*testutil.CastEnum[progressdomain.Status](dest[5], 5) = course.Status
		*testutil.CastPtrTime(dest[6], 6) = course.LastInteractedAt
		*testutil.CastPtrTime(dest[7], 7) = course.AccessExpiresAt

		return nil
	}
}

func fakeChange(n int) progressdomain.CourseChange {
	return progressdomain.CourseChange{
		CourseID:        "course-" + strconv.Itoa(n),
		Slug:            "slug-" + strconv.Itoa(n),
		ProgressPercent: n * 10,
		Status:          progressdomain.StatusInProgress,
		JustCompleted:   n == 2,
	}
}

// fakeChangeScan simulates rows.Scan filling a change in the column order of the recalculation RETURNING, matching scanCourseChange.
func fakeChangeScan(change progressdomain.CourseChange) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[0], 0) = change.CourseID
		*testutil.CastStr(dest[1], 1) = change.Slug
		*testutil.CastInt(dest[2], 2) = change.ProgressPercent
		*testutil.CastEnum[progressdomain.Status](dest[3], 3) = change.Status
		*testutil.CastBool(dest[4], 4) = change.JustCompleted

		return nil
	}
}

// fakeItemScan simulates rows.Scan filling a courseItem in the column order of the items SELECT, matching scanCourseItem.
func fakeItemScan(ci courseItem) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[0], 0) = ci.courseID
		*testutil.CastStr(dest[1], 1) = ci.item.ContentItemID
		*testutil.CastStr(dest[2], 2) = ci.item.Title
		*testutil.CastInt(dest[3], 3) = ci.item.Position
		*testutil.CastBool(dest[4], 4) = ci.item.IsRequired
		*testutil.CastEnum[progressdomain.Status](dest[5], 5) = ci.item.Status
		*testutil.CastPtrTime(dest[6], 6) = ci.item.CompletedAt

		return nil
	}
}
