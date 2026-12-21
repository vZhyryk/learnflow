//go:build integration

package worker

import (
	"context"
	admindomain "learnflow_backend/internal/admin/domain"
	"learnflow_backend/internal/shared/testutil"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	. "github.com/smartystreets/goconvey/convey"
)

func insertNotificationPreferences(ctx context.Context, t *testing.T, tx pgx.Tx, userID string, emailOnAnnouncement bool) {
	t.Helper()

	_, err := tx.Exec(ctx,
		`INSERT INTO notification_preferences (user_id, email_on_announcement) VALUES ($1, $2)`,
		userID, emailOnAnnouncement,
	)
	if err != nil {
		t.Fatalf("insertNotificationPreferences: %v", err)
	}
}

func TestAnnouncementFanOutWorkerQueryRecipients_PlatformWide_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given users backed by real Postgres", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			w := newTestAnnouncementFanOutWorker(tx, nil, &mockAnnouncementRepo{}, defaultTestEntityConfigs())

			optedIn := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-opted-in"))
			insertNotificationPreferences(ctx, t, tx, optedIn, true)

			optedOut := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-opted-out"))
			insertNotificationPreferences(ctx, t, tx, optedOut, false)

			// Registration always creates the preferences row, but a missing row must still count as opted in
			// (the column default is true), so the platform-wide query LEFT JOINs it and uses COALESCE.
			noPrefsRow := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-no-prefs-row"))

			Convey("When querying platform-wide recipients", func() {
				recipients, err := w.queryRecipients(ctx, getAnnouncementUserListSQL, nil)

				So(err, ShouldBeNil)
				So(recipients, ShouldContain, optedIn)
				So(recipients, ShouldNotContain, optedOut)
				So(recipients, ShouldContain, noPrefsRow)
			})
		})
	})
}

func TestAnnouncementFanOutWorkerQueryRecipients_Course_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a course with mixed-access users backed by real Postgres", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			w := newTestAnnouncementFanOutWorker(tx, nil, &mockAnnouncementRepo{}, defaultTestEntityConfigs())
			courseID := testutil.InsertTestCourse(t, tx)

			activeUser := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-course-active"))
			insertNotificationPreferences(ctx, t, tx, activeUser, true)
			testutil.GrantCourseAccess(t, tx, activeUser, courseID, testutil.AccessGrant{})

			revokedUser := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-course-revoked"))
			insertNotificationPreferences(ctx, t, tx, revokedUser, true)
			testutil.GrantCourseAccess(t, tx, revokedUser, courseID, testutil.AccessGrant{Status: "revoked"})

			created := time.Now().Add(-3 * time.Hour)
			granted := time.Now().Add(-2 * time.Hour)
			expired := time.Now().Add(-1 * time.Hour)
			expiredUser := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-course-expired"))
			insertNotificationPreferences(ctx, t, tx, expiredUser, true)
			testutil.GrantCourseAccess(t, tx, expiredUser, courseID, testutil.AccessGrant{
				CreatedAt: &created, GrantedAt: &granted, ExpiresAt: &expired,
			})

			optedOutUser := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-course-opted-out"))
			insertNotificationPreferences(ctx, t, tx, optedOutUser, false)
			testutil.GrantCourseAccess(t, tx, optedOutUser, courseID, testutil.AccessGrant{})

			noPrefsRowUser := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-course-no-prefs"))
			testutil.GrantCourseAccess(t, tx, noPrefsRowUser, courseID, testutil.AccessGrant{})

			Convey("When querying course recipients", func() {
				recipients, err := w.queryRecipients(ctx, getCourseAnnouncementUserListSQL, []any{courseID})

				So(err, ShouldBeNil)
				So(recipients, ShouldContain, activeUser)
				So(recipients, ShouldNotContain, revokedUser)
				So(recipients, ShouldNotContain, expiredUser)
			})

			Convey("A course announcement is mandatory: a user who opted out of announcements still gets it", func() {
				recipients, err := w.queryRecipients(ctx, getCourseAnnouncementUserListSQL, []any{courseID})

				So(err, ShouldBeNil)
				So(recipients, ShouldContain, optedOutUser)
				So(recipients, ShouldContain, noPrefsRowUser)
			})
		})
	})
}

func TestAnnouncementFanOutWorkerQueryRecipients_ContentViaCourse_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a content item reachable only via course access, backed by real Postgres", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			w := newTestAnnouncementFanOutWorker(tx, nil, &mockAnnouncementRepo{}, defaultTestEntityConfigs())
			courseID := testutil.InsertTestCourse(t, tx)
			contentItemID := testutil.InsertTestContentItem(t, tx)

			testutil.LinkContentItemToCourse(t, tx, courseID, contentItemID, 1, true)

			viaCourse := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-content-via-course"))
			insertNotificationPreferences(ctx, t, tx, viaCourse, true)
			testutil.GrantCourseAccess(t, tx, viaCourse, courseID, testutil.AccessGrant{})

			noAccess := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-content-no-access"))
			insertNotificationPreferences(ctx, t, tx, noAccess, true)

			directOptedOut := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-content-direct-opted-out"))
			insertNotificationPreferences(ctx, t, tx, directOptedOut, false)
			testutil.GrantContentAccess(t, tx, directOptedOut, contentItemID, testutil.AccessGrant{})

			viaCourseOptedOut := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-content-course-opted-out"))
			insertNotificationPreferences(ctx, t, tx, viaCourseOptedOut, false)
			testutil.GrantCourseAccess(t, tx, viaCourseOptedOut, courseID, testutil.AccessGrant{})

			Convey("When querying content recipients", func() {
				recipients, err := w.queryRecipients(ctx, getContentAnnouncementUserListSQL, []any{contentItemID})

				So(err, ShouldBeNil)
				So(recipients, ShouldContain, viaCourse)
				So(recipients, ShouldNotContain, noAccess)
			})

			Convey("A content announcement is mandatory: users who opted out of announcements still get it, by direct or course access", func() {
				recipients, err := w.queryRecipients(ctx, getContentAnnouncementUserListSQL, []any{contentItemID})

				So(err, ShouldBeNil)
				So(recipients, ShouldContain, directOptedOut)
				So(recipients, ShouldContain, viaCourseOptedOut)
			})
		})
	})
}

func TestAnnouncementFanOutWorkerFanOut_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a platform-wide announcement and an opted-in user, backed by real Postgres", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			w := newTestAnnouncementFanOutWorker(tx, nil, &mockAnnouncementRepo{}, defaultTestEntityConfigs())

			optedIn := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-e2e"))
			insertNotificationPreferences(ctx, t, tx, optedIn, true)
			announcementID := insertTestAnnouncement(t, tx, optedIn)

			Convey("When fanOut runs, it bulk-inserts announcement_email_deliveries rows", func() {
				err := w.fanOut(ctx, &admindomain.Announcement{ID: announcementID})
				So(err, ShouldBeNil)

				var status string
				err = tx.QueryRow(ctx,
					`SELECT status FROM announcement_email_deliveries WHERE user_id = $1 AND announcement_id = $2`,
					optedIn, announcementID,
				).Scan(&status)
				So(err, ShouldBeNil)
				So(status, ShouldEqual, "pending")
			})

			Convey("When fanOut runs twice for the same announcement, the unique index keeps a single delivery row", func() {
				So(w.fanOut(ctx, &admindomain.Announcement{ID: announcementID}), ShouldBeNil)
				So(w.fanOut(ctx, &admindomain.Announcement{ID: announcementID}), ShouldBeNil)

				var count int
				err := tx.QueryRow(ctx,
					`SELECT COUNT(*) FROM announcement_email_deliveries WHERE user_id = $1 AND announcement_id = $2`,
					optedIn, announcementID,
				).Scan(&count)
				So(err, ShouldBeNil)
				So(count, ShouldEqual, 1)
			})
		})
	})
}
