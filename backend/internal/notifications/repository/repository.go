package notificationsrepository

import (
	notificationsdomain "learnflow_backend/internal/notifications/domain"
	"learnflow_backend/internal/shared/repository"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository is the PostgreSQL implementation of notificationsdomain.NotificationRepository.
type Repository struct {
	repository.BaseRepository
}

// NewRepository returns a new Repository backed by the given connection pool.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{BaseRepository: *repository.NewBaseRepository(pool)}
}

var _ notificationsdomain.NotificationRepository = (*Repository)(nil)
