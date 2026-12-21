package notificationsrepository

import (
	"context"
	"testing"

	notificationsdomain "learnflow_backend/internal/notifications/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

func TestGetUserNotifications(t *testing.T) {
	testutil.TestCountListMethodWithStringArg(t, "GetUserNotifications",
		func(runner *testutil.MockQueryRunner) func(context.Context, pagination.Params, string) ([]*notificationsdomain.Notification, int, error) {
			repo := newTestRepo(runner)
			return func(ctx context.Context, params pagination.Params, userID string) ([]*notificationsdomain.Notification, int, error) {
				return repo.GetUserNotifications(ctx, userID, params, false)
			}
		},
		fakeNotification, fakeNotificationScan)
}

func TestGetUserNotificationsArgs(t *testing.T) {
	Convey("Given a notifications repository", t, func() {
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

		Convey("When page 3 with 10 items is requested, the user id, limit and offset are passed in order", func() {
			_, _, err := repo.GetUserNotifications(context.Background(), "user-1", pagination.NewParams(3, 10), false)

			So(err, ShouldBeNil)
			So(gotListArgs, ShouldResemble, []any{"user-1", false, 10, 20})
			So(gotCountArgs, ShouldResemble, []any{"user-1", false})
		})

		Convey("When only unread notifications are requested, the flag reaches both the list and the count query", func() {
			_, _, err := repo.GetUserNotifications(context.Background(), "user-1", pagination.NewParams(1, 20), true)

			So(err, ShouldBeNil)
			So(gotListArgs, ShouldResemble, []any{"user-1", true, 20, 0})
			So(gotCountArgs, ShouldResemble, []any{"user-1", true})
		})
	})
}

func TestCountUnread(t *testing.T) {
	Convey("Given a notifications repository", t, func() {
		var scanErr error
		var gotArgs []any
		repo := newTestRepo(&testutil.MockQueryRunner{
			QueryRowFn: func(_ context.Context, _ string, args ...any) pgx.Row {
				gotArgs = args
				return &testutil.MockRow{ScanFn: func(dest ...any) error {
					if scanErr != nil {
						return scanErr
					}
					*testutil.CastInt(dest[0], 0) = 4
					return nil
				}}
			},
		})

		Convey("When the count succeeds, it is returned and the query is by user id", func() {
			got, err := repo.CountUnread(context.Background(), "user-1")

			So(err, ShouldBeNil)
			So(got, ShouldEqual, 4)
			So(gotArgs, ShouldResemble, []any{"user-1"})
		})

		Convey("When the database fails, the error is wrapped with the method name", func() {
			scanErr = testutil.ErrDBUnexpected

			_, err := repo.CountUnread(context.Background(), "user-1")

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "repository.CountUnread")
		})
	})
}

func TestMarkRead(t *testing.T) {
	testutil.TestExecMethodArgOrder(t, "MarkRead",
		func(runner *testutil.MockQueryRunner) func(context.Context, string, string) error {
			return newTestRepo(runner).MarkRead
		},
		notificationsdomain.ErrNotificationNotFound)
}

func TestMarkAllRead(t *testing.T) {
	Convey("Given a notifications repository", t, func() {
		var tag pgconn.CommandTag
		var execErr error
		var gotArgs []any
		repo := newTestRepo(&testutil.MockQueryRunner{
			ExecFn: func(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
				gotArgs = args
				return tag, execErr
			},
		})

		Convey("When rows are marked, their number is returned and the statement is by user id", func() {
			tag = pgconn.NewCommandTag("UPDATE 3")

			got, err := repo.MarkAllRead(context.Background(), "user-1")

			So(err, ShouldBeNil)
			So(got, ShouldEqual, 3)
			So(gotArgs, ShouldResemble, []any{"user-1"})
		})

		Convey("When there is nothing to mark, zero is returned without an error", func() {
			tag = pgconn.NewCommandTag("UPDATE 0")

			got, err := repo.MarkAllRead(context.Background(), "user-1")

			So(err, ShouldBeNil)
			So(got, ShouldEqual, 0)
		})

		Convey("When the database fails, the error is wrapped with the method name", func() {
			execErr = testutil.ErrDBUnexpected

			_, err := repo.MarkAllRead(context.Background(), "user-1")

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "repository.MarkAllRead")
		})
	})
}
