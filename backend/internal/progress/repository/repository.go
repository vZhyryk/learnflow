package progressrepository

import (
	progressdomain "learnflow_backend/internal/progress/domain"
	"learnflow_backend/internal/shared/repository"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository is the PostgreSQL implementation of progressdomain.Repository.
type Repository struct {
	repository.BaseRepository
}

var _ progressdomain.Repository = (*Repository)(nil)

// NewRepository returns a new progress Repository.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{BaseRepository: *repository.NewBaseRepository(pool)}
}
