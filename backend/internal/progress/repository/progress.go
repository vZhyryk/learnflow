package progressrepository

import (
	"context"
	"errors"
	"fmt"

	progressdomain "learnflow_backend/internal/progress/domain"
	apperrors "learnflow_backend/internal/shared/errors"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/repository"

	"github.com/jackc/pgx/v5"
)

var _ progressdomain.Repository = (*Repository)(nil)

// ContentExists reports whether the content item is published and not deleted.
func (rep *Repository) ContentExists(ctx context.Context, contentID string) (bool, error) {
	return rep.exists(ctx, contentExistsSQL, "ContentExists", contentID)
}

// UserExists reports whether the user exists and is not deleted.
func (rep *Repository) UserExists(ctx context.Context, userID string) (bool, error) {
	return rep.exists(ctx, userExistsSQL, "UserExists", userID)
}

func (rep *Repository) exists(ctx context.Context, query, method, id string) (bool, error) {
	var found bool
	if err := rep.QueryRunner(ctx).QueryRow(ctx, query, id).Scan(&found); err != nil {
		return false, fmt.Errorf("repository.%s: %w", method, err)
	}

	return found, nil
}

// LockUserProgress serializes the progress writes of one user until the transaction ends.
func (rep *Repository) LockUserProgress(ctx context.Context, userID string) error {
	var locked any
	if err := rep.QueryRunner(ctx).QueryRow(ctx, lockUserProgressSQL, userID).Scan(&locked); err != nil {
		return fmt.Errorf("repository.LockUserProgress: %w", err)
	}

	return nil
}

// CompleteContent marks the item completed; completing it again keeps the first completion time.
func (rep *Repository) CompleteContent(ctx context.Context, userID, contentID string) (progressdomain.CompletedContent, error) {
	var done progressdomain.CompletedContent
	if err := rep.QueryRunner(ctx).QueryRow(ctx, completeContentSQL, userID, contentID).Scan(&done.CompletedAt, &done.AlreadyCompleted); err != nil {
		return progressdomain.CompletedContent{}, fmt.Errorf("repository.CompleteContent: %w", err)
	}

	return done, nil
}

// RecalculateCourses recomputes the progress of every course the user can access that contains the item.
func (rep *Repository) RecalculateCourses(ctx context.Context, userID, contentID string) ([]progressdomain.CourseChange, error) {
	rows, err := rep.QueryRunner(ctx).Query(ctx, recalculateCoursesSQL, userID, contentID)
	if err != nil {
		return nil, fmt.Errorf("repository.RecalculateCourses: %w", err)
	}
	defer rows.Close()

	return repository.CollectRows(rows, "repository.RecalculateCourses", scanCourseChange)
}

// ListUserCourses returns the courses the user has active access to and their total count.
func (rep *Repository) ListUserCourses(ctx context.Context, userID string, params pagination.Params) ([]*progressdomain.CourseProgress, int, error) {
	return repository.GetCountAndParseListWithArgs(ctx, &rep.BaseRepository, listUserCoursesSQL, countUserCoursesSQL,
		"ListUserCourses", &params, scanCourseProgress, []any{userID})
}

// GetUserCourse returns one accessible course with its items, or ErrCourseNotFound.
func (rep *Repository) GetUserCourse(ctx context.Context, userID, slug string) (*progressdomain.CourseDetail, error) {
	course, err := scanCourseProgress(rep.QueryRunner(ctx).QueryRow(ctx, getUserCourseSQL, userID, slug))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.GetUserCourse: %w", err)
	}

	items, err := rep.GetCourseItems(ctx, userID, []string{course.CourseID})
	if err != nil {
		return nil, err
	}

	return &progressdomain.CourseDetail{CourseProgress: *course, Items: items[course.CourseID]}, nil
}

// GetCourseItems returns the items of the courses with the user's state, keyed by course id.
func (rep *Repository) GetCourseItems(ctx context.Context, userID string, courseIDs []string) (map[string][]progressdomain.ItemProgress, error) {
	rows, err := rep.QueryRunner(ctx).Query(ctx, getCourseItemsSQL, userID, courseIDs)
	if err != nil {
		return nil, fmt.Errorf("repository.GetCourseItems: %w", err)
	}
	defer rows.Close()

	items, err := repository.CollectRows(rows, "repository.GetCourseItems", scanCourseItem)
	if err != nil {
		return nil, err
	}

	byCourse := make(map[string][]progressdomain.ItemProgress, len(courseIDs))
	for _, ci := range items {
		byCourse[ci.courseID] = append(byCourse[ci.courseID], ci.item)
	}

	return byCourse, nil
}
