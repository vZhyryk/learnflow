package progressrepository

import (
	progressdomain "learnflow_backend/internal/progress/domain"
	"learnflow_backend/internal/shared/repository"
)

func scanCourseProgress(row repository.RowScanner) (*progressdomain.CourseProgress, error) {
	course := &progressdomain.CourseProgress{}
	err := row.Scan(
		&course.CourseID,
		&course.Slug,
		&course.Title,
		&course.ThumbnailURL,
		&course.ProgressPercent,
		&course.Status,
		&course.LastInteractedAt,
		&course.AccessExpiresAt,
	)
	if err != nil {
		return nil, err
	}

	return course, nil
}

// courseItem is an item row with the id of the course it belongs to.
type courseItem struct {
	courseID string
	item     progressdomain.ItemProgress
}

func scanCourseItem(row repository.RowScanner) (courseItem, error) {
	var ci courseItem
	err := row.Scan(
		&ci.courseID,
		&ci.item.ContentItemID,
		&ci.item.Title,
		&ci.item.Position,
		&ci.item.IsRequired,
		&ci.item.Status,
		&ci.item.CompletedAt,
	)

	return ci, err
}

func scanCourseChange(row repository.RowScanner) (progressdomain.CourseChange, error) {
	var change progressdomain.CourseChange
	err := row.Scan(&change.CourseID, &change.Slug, &change.ProgressPercent, &change.Status, &change.JustCompleted)

	return change, err
}
