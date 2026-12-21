package usersservice

import (
	usersdomain "learnflow_backend/internal/users/domain"
)

// Service implements usersdomain.Service.
type Service struct {
	usersRepo usersdomain.UserProfileRepository
	prefsRepo usersdomain.NotificationPreferencesRepository
}

// New returns a new Service wired to the given repositories.
func New(usersRepo usersdomain.UserProfileRepository, prefsRepo usersdomain.NotificationPreferencesRepository) *Service {
	return &Service{usersRepo: usersRepo, prefsRepo: prefsRepo}
}
