package activityrepository

import (
	activitydomain "learnflow_backend/internal/activity/domain"
	"learnflow_backend/internal/shared/repository"
)

func scanActivityLog(row repository.RowScanner) (*activitydomain.ActivityLog, error) {
	userData := &activitydomain.ActivityLog{}
	err := row.Scan(
		&userData.ID,
		&userData.UserID,
		&userData.EventType,
		&userData.ResourceType,
		&userData.ResourceID,
		&userData.MetadataJSON,
		&userData.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return userData, nil
}
