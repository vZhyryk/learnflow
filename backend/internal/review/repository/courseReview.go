package reviewrepository

import (
	"context"

	reviewdomain "learnflow_backend/internal/review/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/repository"
)

// CreateCourseReview persists a new course review.
func (rep *Repository) CreateCourseReview(ctx context.Context, review *reviewdomain.CourseReview) (*reviewdomain.CourseReview, error) {
	return createReview(ctx, rep, "CreateCourseReview", createCourseReviewSQL, courseReviewsUserCourseUniqueConstraint, scanCourseReview, review.CourseID, review.UserID, review.Rating, review.Comment)
}

// UpdateCourseReview updates an existing course review's rating and comment.
func (rep *Repository) UpdateCourseReview(ctx context.Context, review *reviewdomain.CourseReview) error {
	return rep.changeReview(ctx, "UpdateCourseReview", updateCourseReviewSQL, review.ID, review.Rating, review.Comment)
}

// DeleteCourseReview soft-deletes a course review.
func (rep *Repository) DeleteCourseReview(ctx context.Context, reviewID, userID string) error {
	return rep.changeReview(ctx, "DeleteCourseReview", deleteCourseReviewSQL, reviewID, userID)
}

// GetCourseReviewList returns a paginated list of non-deleted reviews and the total matching count.
func (rep *Repository) GetCourseReviewList(ctx context.Context, params pagination.Params, courseID string, filter reviewdomain.ReviewFilter) ([]*reviewdomain.CourseReview, int, error) {
	query, countQuery, args := rep.applyFilter(getCourseReviewByCourseIDSQL, countCourseReviewsByCourseIDSQL, courseID, filter)

	return repository.GetCountAndParseListWithArgs(ctx, &rep.BaseRepository, query, countQuery, "GetCourseReviewList", &params, scanCourseReview, args)
}

// GetCourseReviewByID retrieves a non-deleted course review by ID.
func (rep *Repository) GetCourseReviewByID(ctx context.Context, reviewID string) (*reviewdomain.CourseReview, error) {
	return getReview(ctx, rep, "GetCourseReviewByID", getCourseReviewByIDSQL, scanCourseReview, reviewID)
}

// GetCourseReviewByUserAndCourseID retrieves a user's non-deleted review for a course, if any.
func (rep *Repository) GetCourseReviewByUserAndCourseID(ctx context.Context, userID, courseID string) (*reviewdomain.CourseReview, error) {
	return getReview(ctx, rep, "GetCourseReviewByUserAndCourseID", getCourseReviewByUserAndCourseIDSQL, scanCourseReview, courseID, userID)
}

// GetCourseReviewStats returns the average rating and review count for a course.
func (rep *Repository) GetCourseReviewStats(ctx context.Context, courseID string) (rating float64, count int, err error) {
	return rep.reviewStats(ctx, "GetCourseReviewStats", getCourseReviewStats, courseID)
}
