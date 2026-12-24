package reviewrepository

import (
	"context"

	reviewdomain "learnflow_backend/internal/review/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/repository"
)

// CreateArticleReview persists a new article review.
func (rep *Repository) CreateArticleReview(ctx context.Context, review *reviewdomain.ArticleReview) (*reviewdomain.ArticleReview, error) {
	return createReview(ctx, rep, "CreateArticleReview", createArticleReviewSQL, articleReviewsUserArticleUniqueConstraint, scanArticleReview, review.ArticleID, review.UserID, review.Rating, review.Comment)
}

// UpdateArticleReview updates an existing article review's rating and comment.
func (rep *Repository) UpdateArticleReview(ctx context.Context, review *reviewdomain.ArticleReview) error {
	return rep.changeReview(ctx, "UpdateArticleReview", updateArticleReviewSQL, review.ID, review.Rating, review.Comment)
}

// DeleteArticleReview soft-deletes a article review.
func (rep *Repository) DeleteArticleReview(ctx context.Context, reviewID, userID string) error {
	return rep.changeReview(ctx, "DeleteArticleReview", deleteArticleReviewSQL, reviewID, userID)
}

// GetArticleReviewList returns a paginated list of non-deleted reviews and the total matching count.
func (rep *Repository) GetArticleReviewList(ctx context.Context, params pagination.Params, articleID string, filter reviewdomain.ReviewFilter) ([]*reviewdomain.ArticleReview, int, error) {
	query, countQuery, args := rep.applyFilter(getArticleReviewByArticleIDSQL, countArticleReviewsByArticleIDSQL, articleID, filter)

	return repository.GetCountAndParseListWithArgs(ctx, &rep.BaseRepository, query, countQuery, "GetArticleReviewList", &params, scanArticleReview, args)
}

// GetArticleReviewByID retrieves a non-deleted article review by ID.
func (rep *Repository) GetArticleReviewByID(ctx context.Context, reviewID string) (*reviewdomain.ArticleReview, error) {
	return getReview(ctx, rep, "GetArticleReviewByID", getArticleReviewByIDSQL, scanArticleReview, reviewID)
}

// GetArticleReviewByUserAndArticleID retrieves a user's non-deleted review for a article, if any.
func (rep *Repository) GetArticleReviewByUserAndArticleID(ctx context.Context, userID, articleID string) (*reviewdomain.ArticleReview, error) {
	return getReview(ctx, rep, "GetArticleReviewByUserAndArticleID", getArticleReviewByUserAndArticleIDSQL, scanArticleReview, articleID, userID)
}

// GetArticleReviewStats returns the average rating and review count for a article.
func (rep *Repository) GetArticleReviewStats(ctx context.Context, articleID string) (rating float64, count int, err error) {
	return rep.reviewStats(ctx, "GetArticleReviewStats", getArticleReviewStats, articleID)
}
