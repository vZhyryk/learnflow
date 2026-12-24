package usersrepository

import (
	"context"
	"testing"

	"learnflow_backend/internal/shared/testutil"
	usersdomain "learnflow_backend/internal/users/domain"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

// fakeScanPrefs simulates rows.Scan populating the three flags, matching scanNotificationPreferences.
func fakeScanPrefs(p *usersdomain.NotificationPreferences) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastBool(dest[0], 0) = p.EmailOnAnnouncement
		*testutil.CastBool(dest[1], 1) = p.EmailOnSupportReply
		*testutil.CastBool(dest[2], 2) = p.EmailOnSupportMessage
		return nil
	}
}

func TestGetNotificationPreferences(t *testing.T) {
	Convey("Given a users repository", t, func() {
		var row *testutil.MockRow
		var gotArgs []any
		repo := newTestRepo(&testutil.MockQueryRunner{
			QueryRowFn: func(_ context.Context, _ string, args ...any) pgx.Row {
				gotArgs = args
				return row
			},
		})

		Convey("When the row exists, the flags are returned flag by flag, queried by the user id", func() {
			stored := &usersdomain.NotificationPreferences{EmailOnAnnouncement: false, EmailOnSupportReply: true, EmailOnSupportMessage: false}
			row = &testutil.MockRow{ScanFn: fakeScanPrefs(stored)}

			got, err := repo.GetNotificationPreferences(context.Background(), testUserID)

			So(err, ShouldBeNil)
			So(got, ShouldResemble, stored)
			So(gotArgs, ShouldResemble, []any{testUserID})
		})

		Convey("When the user has no row, the defaults are returned without an error", func() {
			row = &testutil.MockRow{ScanFn: func(...any) error { return pgx.ErrNoRows }}

			got, err := repo.GetNotificationPreferences(context.Background(), testUserID)

			So(err, ShouldBeNil)
			So(got, ShouldResemble, usersdomain.DefaultNotificationPreferences())
		})

		Convey("When the database returns an unexpected error, it is wrapped with the method name", func() {
			row = &testutil.MockRow{ScanFn: func(...any) error { return testutil.ErrDBUnexpected }}

			got, err := repo.GetNotificationPreferences(context.Background(), testUserID)

			So(got, ShouldBeNil)
			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "repository.GetNotificationPreferences")
		})
	})
}

func TestUpsertNotificationPreferences(t *testing.T) {
	userID := testUserID
	req := usersdomain.ChangeNotificationPreferencesRequest{UserID: &userID, EmailOnAnnouncement: testutil.Ptr(false)}
	want := &usersdomain.NotificationPreferences{EmailOnAnnouncement: false, EmailOnSupportReply: true, EmailOnSupportMessage: true}

	testutil.TestQueryRowMethod(t, "UpsertNotificationPreferences", want, fakeScanPrefs,
		func(runner *testutil.MockQueryRunner) func(context.Context) (*usersdomain.NotificationPreferences, error) {
			return func(ctx context.Context) (*usersdomain.NotificationPreferences, error) {
				return newTestRepo(runner).UpsertNotificationPreferences(ctx, req)
			}
		},
		[]any{req.UserID, req.EmailOnAnnouncement, req.EmailOnSupportReply, req.EmailOnSupportMessage},
		nil)
}
