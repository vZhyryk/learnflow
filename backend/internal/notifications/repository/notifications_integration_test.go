//go:build integration

package notificationsrepository

import (
	"context"
	"testing"
	"time"

	notificationsdomain "learnflow_backend/internal/notifications/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/repository"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

var notificationsBase = time.Date(2041, 5, 1, 10, 0, 0, 0, time.UTC)

func newIntegrationRepo(tx pgx.Tx) *Repository {
	return &Repository{repository.BaseRepository{DB: tx}}
}

// insertNotification stores a row with an explicit created_at, since now() is constant inside one test transaction.
func insertNotification(ctx context.Context, tx pgx.Tx, userID, channel, title string, at time.Time, read bool) string {
	var readAt *time.Time
	if read {
		readAt = &at
	}

	var id string
	So(tx.QueryRow(ctx,
		`INSERT INTO notifications (user_id, kind, channel, title, delivery_status, read_at, created_at)
		 VALUES ($1, 'reminder', $2, $3, 'sent', $4, $5) RETURNING id`,
		userID, channel, title, readAt, at).Scan(&id), ShouldBeNil)

	return id
}

func readAtOf(ctx context.Context, tx pgx.Tx, id string) *time.Time {
	var readAt *time.Time
	So(tx.QueryRow(ctx, `SELECT read_at FROM notifications WHERE id = $1`, id).Scan(&readAt), ShouldBeNil)

	return readAt
}

func TestGetUserNotificationsPayload_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given an in-app notification with a JSON payload", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			repo := newIntegrationRepo(tx)
			owner := testutil.InsertRandomTestUser(t, tx)
			id := insertNotification(ctx, tx, owner, "in_app", "with payload", notificationsBase, false)
			_, err := tx.Exec(ctx, `UPDATE notifications SET payload_json = '{"booking_id":"b-1"}' WHERE id = $1`, id)
			So(err, ShouldBeNil)

			Convey("When the inbox is read, the payload is scanned as raw JSON", func() {
				got, _, err := repo.GetUserNotifications(ctx, owner, pagination.NewParams(1, 20), false)

				So(err, ShouldBeNil)
				So(got, ShouldHaveLength, 1)
				So(string(got[0].Payload), ShouldContainSubstring, `"booking_id"`)
			})
		})
	})
}

func TestGetUserNotifications_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a notifications repository backed by real Postgres", t, func() {
		Convey("A user with no notifications gets an empty page, a zero total and no unread", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				userID := testutil.InsertRandomTestUser(t, tx)

				got, total, err := repo.GetUserNotifications(ctx, userID, pagination.NewParams(1, 20), false)
				unread, unreadErr := repo.CountUnread(ctx, userID)

				So(err, ShouldBeNil)
				So(unreadErr, ShouldBeNil)
				So(got, ShouldNotBeNil)
				So(got, ShouldBeEmpty)
				So(total, ShouldEqual, 0)
				So(unread, ShouldEqual, 0)
			})
		})

		Convey("Only in-app rows are listed, newest first; email log rows are never shown or counted", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				insertNotification(ctx, tx, userID, "in_app", "old", notificationsBase, false)
				insertNotification(ctx, tx, userID, "in_app", "new", notificationsBase.Add(2*time.Hour), true)
				insertNotification(ctx, tx, userID, "email", "mail", notificationsBase.Add(time.Hour), false)

				got, total, err := repo.GetUserNotifications(ctx, userID, pagination.NewParams(1, 20), false)
				unread, unreadErr := repo.CountUnread(ctx, userID)

				So(err, ShouldBeNil)
				So(unreadErr, ShouldBeNil)
				So(total, ShouldEqual, 2)
				So(got, ShouldHaveLength, 2)
				So(*got[0].Title, ShouldEqual, "new")
				So(got[0].ReadAt, ShouldNotBeNil)
				So(*got[1].Title, ShouldEqual, "old")
				So(got[1].ReadAt, ShouldBeNil)
				So(unread, ShouldEqual, 1)
			})
		})
	})
}

func TestGetUserNotificationsScope_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a notifications repository backed by real Postgres", t, func() {
		Convey("Pagination slices the list and keeps the full total", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				for i, title := range []string{"a", "b", "c"} {
					insertNotification(ctx, tx, userID, "in_app", title, notificationsBase.Add(time.Duration(i)*time.Hour), false)
				}

				second, total, err := repo.GetUserNotifications(ctx, userID, pagination.NewParams(2, 2), false)

				So(err, ShouldBeNil)
				So(total, ShouldEqual, 3)
				So(second, ShouldHaveLength, 1)
				So(*second[0].Title, ShouldEqual, "a")
			})
		})

		Convey("With unreadOnly the list and the total hold just the unread in-app rows, so they match the badge", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				insertNotification(ctx, tx, userID, "in_app", "old unread", notificationsBase, false)
				insertNotification(ctx, tx, userID, "in_app", "newer read", notificationsBase.Add(time.Hour), true)
				insertNotification(ctx, tx, userID, "in_app", "newest read", notificationsBase.Add(2*time.Hour), true)
				insertNotification(ctx, tx, userID, "email", "mail", notificationsBase, false)

				got, total, err := repo.GetUserNotifications(ctx, userID, pagination.NewParams(1, 20), true)
				unread, unreadErr := repo.CountUnread(ctx, userID)

				So(err, ShouldBeNil)
				So(unreadErr, ShouldBeNil)
				So(got, ShouldHaveLength, 1)
				So(*got[0].Title, ShouldEqual, "old unread")
				So(total, ShouldEqual, unread)
			})
		})

		Convey("A user sees only their own notifications", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				me := testutil.InsertRandomTestUser(t, tx)
				other := testutil.InsertRandomTestUser(t, tx)
				insertNotification(ctx, tx, me, "in_app", "mine", notificationsBase, false)
				insertNotification(ctx, tx, other, "in_app", "theirs", notificationsBase, false)

				got, total, err := repo.GetUserNotifications(ctx, me, pagination.NewParams(1, 20), false)

				So(err, ShouldBeNil)
				So(total, ShouldEqual, 1)
				So(*got[0].Title, ShouldEqual, "mine")
			})
		})
	})
}

func TestMarkRead_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given an unread in-app notification, backed by real Postgres", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			repo := newIntegrationRepo(tx)
			owner := testutil.InsertRandomTestUser(t, tx)
			id := insertNotification(ctx, tx, owner, "in_app", "n", notificationsBase, false)

			Convey("Marking it read sets read_at and lowers the unread count", func() {
				So(repo.MarkRead(ctx, id, owner), ShouldBeNil)

				So(readAtOf(ctx, tx, id), ShouldNotBeNil)
				unread, err := repo.CountUnread(ctx, owner)
				So(err, ShouldBeNil)
				So(unread, ShouldEqual, 0)
			})

			Convey("Marking an already read notification keeps its original read_at and is not an error", func() {
				readID := insertNotification(ctx, tx, owner, "in_app", "read", notificationsBase, true)

				So(repo.MarkRead(ctx, readID, owner), ShouldBeNil)

				So(readAtOf(ctx, tx, readID).Equal(notificationsBase), ShouldBeTrue)
			})

			Convey("Another user cannot mark it: not found, and it stays unread", func() {
				stranger := testutil.InsertRandomTestUser(t, tx)

				err := repo.MarkRead(ctx, id, stranger)

				So(err, ShouldEqual, notificationsdomain.ErrNotificationNotFound)
				So(readAtOf(ctx, tx, id), ShouldBeNil)
			})

			Convey("An unknown id is not found", func() {
				err := repo.MarkRead(ctx, "00000000-0000-4000-8000-000000000000", owner)

				So(err, ShouldEqual, notificationsdomain.ErrNotificationNotFound)
			})

			Convey("An email log row cannot be marked as read through the inbox", func() {
				emailID := insertNotification(ctx, tx, owner, "email", "mail", notificationsBase, false)

				err := repo.MarkRead(ctx, emailID, owner)

				So(err, ShouldEqual, notificationsdomain.ErrNotificationNotFound)
				So(readAtOf(ctx, tx, emailID), ShouldBeNil)
			})
		})
	})
}

func TestMarkAllRead_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a user with read and unread notifications, backed by real Postgres", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			repo := newIntegrationRepo(tx)
			me := testutil.InsertRandomTestUser(t, tx)
			other := testutil.InsertRandomTestUser(t, tx)
			alreadyRead := insertNotification(ctx, tx, me, "in_app", "read", notificationsBase, true)
			unreadA := insertNotification(ctx, tx, me, "in_app", "a", notificationsBase.Add(time.Hour), false)
			insertNotification(ctx, tx, me, "in_app", "b", notificationsBase.Add(2*time.Hour), false)
			emailRow := insertNotification(ctx, tx, me, "email", "mail", notificationsBase, false)
			othersRow := insertNotification(ctx, tx, other, "in_app", "theirs", notificationsBase, false)
			firstRead := readAtOf(ctx, tx, alreadyRead)

			marked, err := repo.MarkAllRead(ctx, me)

			Convey("Only the unread in-app rows of this user are changed, and their number is returned", func() {
				So(err, ShouldBeNil)
				So(marked, ShouldEqual, 2)
				So(readAtOf(ctx, tx, unreadA), ShouldNotBeNil)
				So(readAtOf(ctx, tx, emailRow), ShouldBeNil)
				So(readAtOf(ctx, tx, othersRow), ShouldBeNil)
			})

			Convey("A notification that was already read keeps its original read_at", func() {
				So(readAtOf(ctx, tx, alreadyRead).Equal(*firstRead), ShouldBeTrue)
			})

			Convey("A second call has nothing left to mark", func() {
				again, err := repo.MarkAllRead(ctx, me)

				So(err, ShouldBeNil)
				So(again, ShouldEqual, 0)
			})
		})
	})
}
