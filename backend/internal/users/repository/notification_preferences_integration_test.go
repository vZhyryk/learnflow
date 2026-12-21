//go:build integration

package usersrepository

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"

	"learnflow_backend/internal/shared/repository"
	"learnflow_backend/internal/shared/testutil"
	usersdomain "learnflow_backend/internal/users/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

func newPrefsIntegrationRepo(tx pgx.Tx) *Repository {
	return &Repository{repository.BaseRepository{DB: tx}}
}

func countPrefsRows(ctx context.Context, tx pgx.Tx, userID string) int {
	var n int
	So(tx.QueryRow(ctx, `SELECT COUNT(*) FROM notification_preferences WHERE user_id = $1`, userID).Scan(&n), ShouldBeNil)

	return n
}

func TestGetNotificationPreferences_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a users repository backed by real Postgres", t, func() {
		Convey("A user without a preferences row gets the defaults, and no row is created by reading", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newPrefsIntegrationRepo(tx)
				userID := testutil.InsertRandomTestUser(t, tx)

				got, err := repo.GetNotificationPreferences(ctx, userID)

				So(err, ShouldBeNil)
				So(got, ShouldResemble, usersdomain.DefaultNotificationPreferences())
				So(countPrefsRows(ctx, tx, userID), ShouldEqual, 0)
			})
		})

		Convey("A stored row is returned flag by flag", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newPrefsIntegrationRepo(tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				_, err := tx.Exec(ctx,
					`INSERT INTO notification_preferences (user_id, email_on_announcement, email_on_support_reply, email_on_support_message) VALUES ($1, false, true, false)`, userID)
				So(err, ShouldBeNil)

				got, err := repo.GetNotificationPreferences(ctx, userID)

				So(err, ShouldBeNil)
				So(got, ShouldResemble, &usersdomain.NotificationPreferences{EmailOnAnnouncement: false, EmailOnSupportReply: true, EmailOnSupportMessage: false})
			})
		})
	})
}

func TestUpsertNotificationPreferencesCreate_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a user without a preferences row, backed by real Postgres", t, func() {
		Convey("The row is created: the flag that was sent is applied, the others take the column default", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newPrefsIntegrationRepo(tx)
				userID := testutil.InsertRandomTestUser(t, tx)

				got, err := repo.UpsertNotificationPreferences(ctx, usersdomain.ChangeNotificationPreferencesRequest{UserID: &userID, EmailOnAnnouncement: testutil.Ptr(false)})

				So(err, ShouldBeNil)
				So(got, ShouldResemble, &usersdomain.NotificationPreferences{EmailOnAnnouncement: false, EmailOnSupportReply: true, EmailOnSupportMessage: true})
				So(countPrefsRows(ctx, tx, userID), ShouldEqual, 1)
			})
		})

		Convey("An unknown user id violates the foreign key", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newPrefsIntegrationRepo(tx)
				unknown := "00000000-0000-4000-8000-000000000000"

				_, err := repo.UpsertNotificationPreferences(ctx, usersdomain.ChangeNotificationPreferencesRequest{UserID: &unknown, EmailOnAnnouncement: testutil.Ptr(false)})

				var pgErr *pgconn.PgError
				So(errors.As(err, &pgErr), ShouldBeTrue)
				So(pgErr.Code, ShouldEqual, "23503")
			})
		})
	})
}

func TestUpsertNotificationPreferencesUpdate_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a user with a preferences row, backed by real Postgres", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			repo := newPrefsIntegrationRepo(tx)
			userID := testutil.InsertRandomTestUser(t, tx)
			_, err := tx.Exec(ctx,
				`INSERT INTO notification_preferences (user_id, email_on_announcement, email_on_support_reply, email_on_support_message) VALUES ($1, true, false, true)`, userID)
			So(err, ShouldBeNil)

			Convey("Only the flag that was sent changes, the others keep their stored value", func() {
				got, err := repo.UpsertNotificationPreferences(ctx, usersdomain.ChangeNotificationPreferencesRequest{UserID: &userID, EmailOnSupportMessage: testutil.Ptr(false)})

				So(err, ShouldBeNil)
				So(got, ShouldResemble, &usersdomain.NotificationPreferences{EmailOnAnnouncement: true, EmailOnSupportReply: false, EmailOnSupportMessage: false})
			})

			Convey("A flag set to true over a stored false is applied, not skipped as unset", func() {
				got, err := repo.UpsertNotificationPreferences(ctx, usersdomain.ChangeNotificationPreferencesRequest{UserID: &userID, EmailOnSupportReply: testutil.Ptr(true)})

				So(err, ShouldBeNil)
				So(got.EmailOnSupportReply, ShouldBeTrue)
			})

			Convey("The change is persisted: a following read returns it, and the row count stays one", func() {
				_, err := repo.UpsertNotificationPreferences(ctx, usersdomain.ChangeNotificationPreferencesRequest{UserID: &userID, EmailOnAnnouncement: testutil.Ptr(false)})
				So(err, ShouldBeNil)

				got, err := repo.GetNotificationPreferences(ctx, userID)

				So(err, ShouldBeNil)
				So(got.EmailOnAnnouncement, ShouldBeFalse)
				So(countPrefsRows(ctx, tx, userID), ShouldEqual, 1)
			})

			Convey("All three flags can be changed in one request", func() {
				got, err := repo.UpsertNotificationPreferences(ctx, usersdomain.ChangeNotificationPreferencesRequest{
					UserID: &userID, EmailOnAnnouncement: testutil.Ptr(false), EmailOnSupportReply: testutil.Ptr(true), EmailOnSupportMessage: testutil.Ptr(false),
				})

				So(err, ShouldBeNil)
				So(got, ShouldResemble, &usersdomain.NotificationPreferences{EmailOnAnnouncement: false, EmailOnSupportReply: true, EmailOnSupportMessage: false})
			})
		})
	})
}

// The flag set is mirrored by hand in the domain struct, the repository queries and the worker; this fails when a
// migration adds or drops a flag column without the Go side following.
func TestNotificationPreferencesColumnsMatchDomain_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given the notification_preferences table", t, func() {
		rows, err := pool.Query(context.Background(),
			`SELECT column_name FROM information_schema.columns
			 WHERE table_name = 'notification_preferences' AND column_name LIKE 'email\_on\_%' ORDER BY column_name`)
		So(err, ShouldBeNil)
		defer rows.Close()

		var columns []string
		for rows.Next() {
			var name string
			So(rows.Scan(&name), ShouldBeNil)
			columns = append(columns, name)
		}
		So(rows.Err(), ShouldBeNil)

		Convey("The flag columns are exactly the JSON fields of the domain preferences", func() {
			typ := reflect.TypeOf(usersdomain.NotificationPreferences{})
			fields := make([]string, 0, typ.NumField())
			for i := range typ.NumField() {
				fields = append(fields, typ.Field(i).Tag.Get("json"))
			}
			sort.Strings(fields)

			So(columns, ShouldResemble, fields)
		})
	})
}
