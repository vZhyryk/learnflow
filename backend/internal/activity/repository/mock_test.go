package activityrepository

import (
	"encoding/json"
	"strconv"
	"time"

	activitydomain "learnflow_backend/internal/activity/domain"
	"learnflow_backend/internal/shared/repository"
	"learnflow_backend/internal/shared/testutil"
)

func newTestRepo(runner *testutil.MockQueryRunner) *Repository {
	return &Repository{repository.BaseRepository{DB: runner}}
}

func fakeActivity(n int) *activitydomain.ActivityLog {
	userID := "user-1"

	return &activitydomain.ActivityLog{
		ID:           "activity-" + strconv.Itoa(n),
		UserID:       &userID,
		EventType:    activitydomain.EventTypeCreate,
		ResourceType: activitydomain.ResourceTypeBooking,
		ResourceID:   "22222222-2222-2222-2222-22222222222" + strconv.Itoa(n),
		MetadataJSON: json.RawMessage(`{"n":` + strconv.Itoa(n) + `}`),
		CreatedAt:    time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC),
	}
}

// fakeActivityScan simulates rows.Scan populating an entry in the column order of the activity SELECT, matching scanActivityLog.
func fakeActivityScan(entry *activitydomain.ActivityLog) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[0], 0) = entry.ID
		*testutil.CastPtrStr(dest[1], 1) = entry.UserID
		*testutil.CastEnum[activitydomain.EventType](dest[2], 2) = entry.EventType
		*testutil.CastEnum[activitydomain.ResourceType](dest[3], 3) = entry.ResourceType
		*testutil.CastStr(dest[4], 4) = entry.ResourceID
		*testutil.CastEnum[json.RawMessage](dest[5], 5) = entry.MetadataJSON
		*testutil.CastTime(dest[6], 6) = entry.CreatedAt

		return nil
	}
}
