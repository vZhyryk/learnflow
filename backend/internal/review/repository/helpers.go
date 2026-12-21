package reviewrepository

import (
	"context"
	"errors"
	"fmt"

	"learnflow_backend/internal/infrastructure/db"
	reviewdomain "learnflow_backend/internal/review/domain"
	"learnflow_backend/internal/shared/repository"

	"github.com/jackc/pgx/v5"
)

// The course, content and article review methods differ only in names and SQL, so each one delegates to these
// helpers; op is the public method name used in the error prefix.

func createReview[T any](ctx context.Context, rep *Repository, op, query, uniqueConstraint string, scan func(repository.RowScanner) (*T, error), args ...any) (*T, error) {
	created, err := scan(rep.QueryRunner(ctx).QueryRow(ctx, query, args...))
	if db.IsUniqueViolation(err, uniqueConstraint) {
		return nil, reviewdomain.ErrAlreadyReviewed
	}
	if err != nil {
		return nil, fmt.Errorf("repository.%s: %w", op, err)
	}

	return created, nil
}

// changeReview runs an UPDATE or a soft DELETE; no affected row means the review does not exist.
func (rep *Repository) changeReview(ctx context.Context, op, query string, args ...any) error {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("repository.%s: %w", op, err)
	}

	if tag.RowsAffected() == 0 {
		return reviewdomain.ErrReviewNotFound
	}

	return nil
}

func getReview[T any](ctx context.Context, rep *Repository, op, query string, scan func(repository.RowScanner) (*T, error), args ...any) (*T, error) {
	review, err := scan(rep.QueryRunner(ctx).QueryRow(ctx, query, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, reviewdomain.ErrReviewNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.%s: %w", op, err)
	}

	return review, nil
}

// reviewStats returns the average rating and the number of reviews of one course, content item or article.
func (rep *Repository) reviewStats(ctx context.Context, op, query, id string) (rating float64, count int, err error) {
	err = rep.QueryRunner(ctx).QueryRow(ctx, query, id).Scan(&rating, &count)
	if err != nil {
		return 0, 0, fmt.Errorf("repository.%s: %w", op, err)
	}

	return rating, count, nil
}
