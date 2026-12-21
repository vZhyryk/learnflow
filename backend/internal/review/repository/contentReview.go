package reviewrepository

import (
	"context"

	reviewdomain "learnflow_backend/internal/review/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/repository"
)

// CreateContentReview persists a new content item review.
func (rep *Repository) CreateContentReview(ctx context.Context, review *reviewdomain.ContentReview) (*reviewdomain.ContentReview, error) {
	return createReview(ctx, rep, "CreateContentReview", createContentReviewSQL, contentReviewsUserContentUniqueConstraint, scanContentReview, review.ContentID, review.UserID, review.Rating, review.Comment)
}

// UpdateContentReview updates an existing content item review's rating and comment.
func (rep *Repository) UpdateContentReview(ctx context.Context, review *reviewdomain.ContentReview) error {
	return rep.changeReview(ctx, "UpdateContentReview", updateContentReviewSQL, review.ID, review.Rating, review.Comment)
}

// DeleteContentReview soft-deletes a content item review.
func (rep *Repository) DeleteContentReview(ctx context.Context, reviewID, userID string) error {
	return rep.changeReview(ctx, "DeleteContentReview", deleteContentReviewSQL, reviewID, userID)
}

// GetContentReviewList returns a paginated list of non-deleted reviews and the total matching count.
func (rep *Repository) GetContentReviewList(ctx context.Context, params pagination.Params, contentID string, filter reviewdomain.ReviewFilter) ([]*reviewdomain.ContentReview, int, error) {
	query, countQuery, args := rep.applyFilter(getContentReviewByContentIDSQL, countContentReviewsByContentIDSQL, contentID, filter)

	return repository.GetCountAndParseListWithArgs(ctx, &rep.BaseRepository, query, countQuery, "GetContentReviewList", &params, scanContentReview, args)
}

// GetContentReviewByID retrieves a non-deleted content item review by ID.
func (rep *Repository) GetContentReviewByID(ctx context.Context, reviewID string) (*reviewdomain.ContentReview, error) {
	return getReview(ctx, rep, "GetContentReviewByID", getContentReviewByIDSQL, scanContentReview, reviewID)
}

// GetContentReviewByUserAndContentID retrieves a user's non-deleted review for a content item, if any.
func (rep *Repository) GetContentReviewByUserAndContentID(ctx context.Context, userID, contentID string) (*reviewdomain.ContentReview, error) {
	return getReview(ctx, rep, "GetContentReviewByUserAndContentID", getContentReviewByUserAndContentIDSQL, scanContentReview, contentID, userID)
}

// GetContentReviewStats returns the average rating and review count for a content item.
func (rep *Repository) GetContentReviewStats(ctx context.Context, contentID string) (rating float64, count int, err error) {
	return rep.reviewStats(ctx, "GetContentReviewStats", getContentReviewStats, contentID)
}
