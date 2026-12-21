package activityrepository

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	activitydomain "learnflow_backend/internal/activity/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

func TestInsertLog(t *testing.T) {
	Convey("Given an activity repository", t, func() {
		var gotArgs []any
		var execErr error
		repo := newTestRepo(&testutil.MockQueryRunner{
			ExecFn: func(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
				gotArgs = args
				return pgconn.CommandTag{}, execErr
			},
		})
		entry := fakeActivity(1)
		insert := func(e *activitydomain.ActivityLog) error {
			return repo.InsertLog(context.Background(), e.UserID, string(e.EventType), string(e.ResourceType), e.ResourceID, e.MetadataJSON)
		}

		Convey("When the insert succeeds, every column is passed in order", func() {
			err := insert(entry)

			So(err, ShouldBeNil)
			So(gotArgs, ShouldResemble, []any{entry.UserID, string(entry.EventType), string(entry.ResourceType), entry.ResourceID, []byte(entry.MetadataJSON)})
		})

		Convey("When the entry has no metadata, NULL is written instead of an empty value", func() {
			entry.MetadataJSON = nil

			err := insert(entry)

			So(err, ShouldBeNil)
			So(gotArgs, ShouldHaveLength, 5)
			So(gotArgs[4], ShouldBeNil)
		})

		Convey("When the entry is anonymous, a NULL user id is written", func() {
			entry.UserID = nil

			err := insert(entry)

			So(err, ShouldBeNil)
			So(gotArgs[0], ShouldEqual, (*string)(nil))
		})

		Convey("When the database returns an unexpected error", func() {
			execErr = testutil.ErrDBUnexpected

			err := insert(entry)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "repository.InsertLog")
			So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)
		})
	})
}

func TestInsertLogValidation(t *testing.T) {
	Convey("Given an activity repository whose database must not be reached", t, func() {
		repo := newTestRepo(&testutil.MockQueryRunner{})

		cases := []struct {
			name   string
			mutate func(*activitydomain.ActivityLog)
			want   error
		}{
			{"an unknown event type", func(e *activitydomain.ActivityLog) { e.EventType = "explode" }, activitydomain.ErrInvalidEventType},
			{"an unknown resource type", func(e *activitydomain.ActivityLog) { e.ResourceType = "spaceship" }, activitydomain.ErrInvalidResourceType},
			{"an empty resource id", func(e *activitydomain.ActivityLog) { e.ResourceID = "" }, activitydomain.ErrResourceIDRequired},
			{"metadata that is not JSON", func(e *activitydomain.ActivityLog) { e.MetadataJSON = json.RawMessage(`{broken`) }, activitydomain.ErrInvalidMetadata},
		}

		for _, tc := range cases {
			Convey("When the entry has "+tc.name, func() {
				entry := fakeActivity(1)
				tc.mutate(entry)

				err := repo.InsertLog(context.Background(), entry.UserID, string(entry.EventType), string(entry.ResourceType), entry.ResourceID, entry.MetadataJSON)

				So(errors.Is(err, tc.want), ShouldBeTrue)
				So(err.Error(), ShouldContainSubstring, "repository.InsertLog")
			})
		}
	})
}

func TestGetUserActivity(t *testing.T) {
	testutil.TestCountListMethodWithStringArg(t, "GetUserActivity",
		func(runner *testutil.MockQueryRunner) func(context.Context, pagination.Params, string) ([]*activitydomain.ActivityLog, int, error) {
			repo := newTestRepo(runner)
			return func(ctx context.Context, params pagination.Params, userID string) ([]*activitydomain.ActivityLog, int, error) {
				return repo.GetUserActivity(ctx, userID, params)
			}
		},
		fakeActivity, fakeActivityScan)
}

func TestGetUserActivityArgs(t *testing.T) {
	Convey("Given an activity repository", t, func() {
		var gotListArgs, gotCountArgs []any
		repo := newTestRepo(&testutil.MockQueryRunner{
			QueryRowFn: func(_ context.Context, _ string, args ...any) pgx.Row {
				gotCountArgs = args
				return &testutil.MockRow{ScanFn: func(dest ...any) error {
					*testutil.CastInt(dest[0], 0) = 0
					return nil
				}}
			},
			QueryFn: func(_ context.Context, _ string, args ...any) (pgx.Rows, error) {
				gotListArgs = args
				return &testutil.MockRows{}, nil
			},
		})

		Convey("When page 3 with 10 items per page is requested, the user id, limit and offset are passed in order", func() {
			_, _, err := repo.GetUserActivity(context.Background(), "user-1", pagination.NewParams(3, 10))

			So(err, ShouldBeNil)
			So(gotListArgs, ShouldResemble, []any{"user-1", 10, 20})
			So(gotCountArgs, ShouldResemble, []any{"user-1"})
		})
	})
}
