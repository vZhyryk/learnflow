// Package supportrepository is the PostgreSQL implementation of the support chat repository.
package supportrepository

import (
	"learnflow_backend/internal/shared/repository"
	supportdomain "learnflow_backend/internal/support/domain"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository is the PostgreSQL implementation of supportdomain.Repository.
type Repository struct {
	repository.BaseRepository
}

// NewRepository returns a new Repository backed by the given connection pool.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{BaseRepository: *repository.NewBaseRepository(pool)}
}

var _ supportdomain.Repository = (*Repository)(nil)
