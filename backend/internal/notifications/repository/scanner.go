package notificationsrepository

import (
	notificationsdomain "learnflow_backend/internal/notifications/domain"
	"learnflow_backend/internal/shared/repository"
)

func scanNotification(row repository.RowScanner) (*notificationsdomain.Notification, error) {
	n := &notificationsdomain.Notification{}
	err := row.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.Payload, &n.ReadAt, &n.CreatedAt)
	if err != nil {
		return nil, err
	}
	return n, nil
}
