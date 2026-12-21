package activityrepository

import (
	"learnflow_backend/internal/shared/repository"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository is the PostgreSQL implementation of activitydomain.ActivityRepository.
type Repository struct {
	repository.BaseRepository
}

// NewRepository returns a new activity Repository.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{BaseRepository: *repository.NewBaseRepository(pool)}
}
