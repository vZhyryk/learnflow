package notificationsrepository

import (
	"encoding/json"
	"strconv"
	"time"

	notificationsdomain "learnflow_backend/internal/notifications/domain"
	"learnflow_backend/internal/shared/repository"
	"learnflow_backend/internal/shared/testutil"
)

func newTestRepo(runner *testutil.MockQueryRunner) *Repository {
	return &Repository{repository.BaseRepository{DB: runner}}
}

func fakeNotification(n int) *notificationsdomain.Notification {
	title, body := "title "+strconv.Itoa(n), "body "+strconv.Itoa(n)
	readAt := time.Date(2026, 12, 21, 13, 0, 0, 0, time.UTC)

	return &notificationsdomain.Notification{
		ID:        "notification-" + strconv.Itoa(n),
		Kind:      "reminder",
		Title:     &title,
		Body:      &body,
		Payload:   json.RawMessage(`{"n":` + strconv.Itoa(n) + `}`),
		ReadAt:    &readAt,
		CreatedAt: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC),
	}
}

// fakeNotificationScan simulates rows.Scan populating a notification in the column order of the SELECT, matching scanNotification.
func fakeNotificationScan(n *notificationsdomain.Notification) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[0], 0) = n.ID
		*testutil.CastStr(dest[1], 1) = n.Kind
		*testutil.CastPtrStr(dest[2], 2) = n.Title
		*testutil.CastPtrStr(dest[3], 3) = n.Body
		*testutil.CastEnum[json.RawMessage](dest[4], 4) = n.Payload
		*testutil.CastPtrTime(dest[5], 5) = n.ReadAt
		*testutil.CastTime(dest[6], 6) = n.CreatedAt

		return nil
	}
}
