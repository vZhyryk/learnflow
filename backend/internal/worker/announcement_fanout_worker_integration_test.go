//go:build integration

package worker

import (
	"context"
	"fmt"
	admindomain "learnflow_backend/internal/admin/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/redis/go-redis/v9"

	. "github.com/smartystreets/goconvey/convey"
)

// recipientsOf fans the announcement out and returns the users who got a delivery row.
func recipientsOf(ctx context.Context, t *testing.T, tx pgx.Tx, w *AnnouncementFanOutWorker, announcement *admindomain.Announcement) []string {
	t.Helper()

	if err := w.fanOut(ctx, announcement); err != nil {
		t.Fatalf("fanOut: %v", err)
	}

	rows, err := tx.Query(ctx, `SELECT user_id FROM announcement_email_deliveries WHERE announcement_id = $1`, announcement.ID)
	if err != nil {
		t.Fatalf("query deliveries: %v", err)
	}
	defer rows.Close()

	var userIDs []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			t.Fatalf("scan delivery: %v", err)
		}
		userIDs = append(userIDs, id)
	}
	if err = rows.Err(); err != nil {
		t.Fatalf("deliveries rows: %v", err)
	}

	return userIDs
}

// scopedAnnouncement inserts an announcement created by creatorID and returns it scoped to the given entity.
func scopedAnnouncement(t *testing.T, tx pgx.Tx, creatorID string, entityType admindomain.EntityType, entityID string) *admindomain.Announcement {
	t.Helper()

	return &admindomain.Announcement{ID: insertTestAnnouncement(t, tx, creatorID), EntityType: &entityType, EntityID: &entityID}
}

func TestAnnouncementFanOutWorkerRecipients_PlatformWide_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given users backed by real Postgres", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			w := newTestAnnouncementFanOutWorker(tx, nil, &testutil.MockAnnouncementRepo{}, defaultTestEntityConfigs())

			optedIn := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-opted-in"))
			insertNotificationPreferences(ctx, t, tx, optedIn, true, true)

			optedOut := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-opted-out"))
			insertNotificationPreferences(ctx, t, tx, optedOut, false, true)

			// Registration always creates the preferences row, but a missing row must still count as opted in
			// (the column default is true), so the platform-wide query LEFT JOINs it and uses COALESCE.
			noPrefsRow := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-no-prefs-row"))

			Convey("When fanning out a platform-wide announcement", func() {
				recipients := recipientsOf(ctx, t, tx, w, &admindomain.Announcement{ID: insertTestAnnouncement(t, tx, optedIn)})

				So(recipients, ShouldContain, optedIn)
				So(recipients, ShouldNotContain, optedOut)
				So(recipients, ShouldContain, noPrefsRow)
			})
		})
	})
}

func TestAnnouncementFanOutWorkerRecipients_Course_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a course with mixed-access users backed by real Postgres", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			w := newTestAnnouncementFanOutWorker(tx, nil, &testutil.MockAnnouncementRepo{}, defaultTestEntityConfigs())
			courseID := testutil.InsertTestCourse(t, tx)

			activeUser := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-course-active"))
			insertNotificationPreferences(ctx, t, tx, activeUser, true, true)
			testutil.GrantCourseAccess(t, tx, activeUser, courseID, testutil.AccessGrant{})

			revokedUser := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-course-revoked"))
			insertNotificationPreferences(ctx, t, tx, revokedUser, true, true)
			testutil.GrantCourseAccess(t, tx, revokedUser, courseID, testutil.AccessGrant{Status: "revoked"})

			created := time.Now().Add(-3 * time.Hour)
			granted := time.Now().Add(-2 * time.Hour)
			expired := time.Now().Add(-1 * time.Hour)
			expiredUser := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-course-expired"))
			insertNotificationPreferences(ctx, t, tx, expiredUser, true, true)
			testutil.GrantCourseAccess(t, tx, expiredUser, courseID, testutil.AccessGrant{
				CreatedAt: &created, GrantedAt: &granted, ExpiresAt: &expired,
			})

			optedOutUser := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-course-opted-out"))
			insertNotificationPreferences(ctx, t, tx, optedOutUser, false, true)
			testutil.GrantCourseAccess(t, tx, optedOutUser, courseID, testutil.AccessGrant{})

			noPrefsRowUser := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-course-no-prefs"))
			testutil.GrantCourseAccess(t, tx, noPrefsRowUser, courseID, testutil.AccessGrant{})

			Convey("When fanning out a course announcement", func() {
				recipients := recipientsOf(ctx, t, tx, w, scopedAnnouncement(t, tx, activeUser, admindomain.CourseEntityType, courseID))

				So(recipients, ShouldContain, activeUser)
				So(recipients, ShouldNotContain, revokedUser)
				So(recipients, ShouldNotContain, expiredUser)
			})

			Convey("A course announcement is mandatory: a user who opted out of announcements still gets it", func() {
				recipients := recipientsOf(ctx, t, tx, w, scopedAnnouncement(t, tx, activeUser, admindomain.CourseEntityType, courseID))

				So(recipients, ShouldContain, optedOutUser)
				So(recipients, ShouldContain, noPrefsRowUser)
			})
		})
	})
}

func TestAnnouncementFanOutWorkerRecipients_ContentViaCourse_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a content item reachable only via course access, backed by real Postgres", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			w := newTestAnnouncementFanOutWorker(tx, nil, &testutil.MockAnnouncementRepo{}, defaultTestEntityConfigs())
			courseID := testutil.InsertTestCourse(t, tx)
			contentItemID := testutil.InsertTestContentItem(t, tx)

			testutil.LinkContentItemToCourse(t, tx, courseID, contentItemID, 1, true)

			viaCourse := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-content-via-course"))
			insertNotificationPreferences(ctx, t, tx, viaCourse, true, true)
			testutil.GrantCourseAccess(t, tx, viaCourse, courseID, testutil.AccessGrant{})

			noAccess := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-content-no-access"))
			insertNotificationPreferences(ctx, t, tx, noAccess, true, true)

			directOptedOut := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-content-direct-opted-out"))
			insertNotificationPreferences(ctx, t, tx, directOptedOut, false, true)
			testutil.GrantContentAccess(t, tx, directOptedOut, contentItemID, testutil.AccessGrant{})

			viaCourseOptedOut := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-content-course-opted-out"))
			insertNotificationPreferences(ctx, t, tx, viaCourseOptedOut, false, true)
			testutil.GrantCourseAccess(t, tx, viaCourseOptedOut, courseID, testutil.AccessGrant{})

			Convey("When fanning out a content announcement", func() {
				recipients := recipientsOf(ctx, t, tx, w, scopedAnnouncement(t, tx, viaCourse, admindomain.ContentEntityType, contentItemID))

				So(recipients, ShouldContain, viaCourse)
				So(recipients, ShouldNotContain, noAccess)
			})

			Convey("A content announcement is mandatory: users who opted out of announcements still get it, by direct or course access", func() {
				recipients := recipientsOf(ctx, t, tx, w, scopedAnnouncement(t, tx, viaCourse, admindomain.ContentEntityType, contentItemID))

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
			w := newTestAnnouncementFanOutWorker(tx, nil, &testutil.MockAnnouncementRepo{}, defaultTestEntityConfigs())

			optedIn := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-e2e"))
			insertNotificationPreferences(ctx, t, tx, optedIn, true, true)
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

			Convey("When a course has more recipients than one insert batch, every one of them gets a delivery row", func() {
				courseID := testutil.InsertTestCourse(t, tx)
				for i := 0; i < 501; i++ {
					userID := testutil.InsertTestUser(t, tx, testutil.RandomTestEmail(t, "fanout-chunk"))
					testutil.GrantCourseAccess(t, tx, userID, courseID, testutil.AccessGrant{})
				}
				announcement := &admindomain.Announcement{ID: announcementID, EntityType: testutil.Ptr(admindomain.CourseEntityType), EntityID: &courseID}

				So(w.fanOut(ctx, announcement), ShouldBeNil)

				var count int
				So(tx.QueryRow(ctx, `SELECT COUNT(*) FROM announcement_email_deliveries WHERE announcement_id = $1`, announcementID).Scan(&count), ShouldBeNil)
				So(count, ShouldEqual, 501)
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

func TestAnnouncementFanOutWorkerParseMessageIdempotency_Integration(t *testing.T) {
	client := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
	testutil.CleanupClose(t, client)

	Convey("Given an email announcement and real Redis", t, func() {
		announcementID := fmt.Sprintf("ann-idem-%d", time.Now().UnixNano())
		announcementRepo := &testutil.MockAnnouncementRepo{
			GetAnnouncementByIDFn: func(_ context.Context, id string) (*admindomain.Announcement, error) {
				return &admindomain.Announcement{ID: id, Channels: []admindomain.Channel{admindomain.EmailChannel}}, nil
			},
		}
		w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, client, announcementRepo, defaultTestEntityConfigs())
		message := fmt.Sprintf(`{"announcement_id":%q}`, announcementID)
		key := generateIdempotencyKey(events.AnnouncementPayload{AnnouncementID: announcementID})
		t.Cleanup(func() {
			if err := client.Del(context.Background(), key).Err(); err != nil {
				t.Logf("cleanup del: %v", err)
			}
		})

		Convey("When the same announcement is taken up twice, the second attempt is reported as already processed", func() {
			_, _, _, err := w.parseMessage(context.Background(), message)
			So(err, ShouldBeNil)

			_, _, _, err = w.parseMessage(context.Background(), message)

			So(err, ShouldEqual, errAlreadyProcessed)
		})
	})
}

func TestAnnouncementFanOutWorkerMoveToDLQ_Integration(t *testing.T) {
	Convey("Given a fan-out that holds its idempotency key", t, func() {
		ctx := context.Background()
		client := testutil.NewTestRedisClient(t)
		key := "processed:announcement:move-to-dlq"
		So(client.Set(ctx, key, "1", time.Minute).Err(), ShouldBeNil)
		var persistErr error
		runner := &testutil.MockQueryRunner{ExecFn: func(context.Context, string, ...any) (pgconn.CommandTag, error) {
			return pgconn.NewCommandTag("INSERT 0 1"), persistErr
		}}
		w := newTestAnnouncementFanOutWorker(runner, client, &testutil.MockAnnouncementRepo{}, defaultTestEntityConfigs())
		move := func() {
			w.moveToDLQ(ctx, &events.AnnouncementPayload{AnnouncementID: "ann-1"}, key, testutil.ErrDBUnexpected)
		}

		Convey("A stored failed job releases the key, so a replay runs", func() {
			move()

			So(client.Exists(ctx, key).Val(), ShouldEqual, 0)
		})

		Convey("A failed job that cannot be stored keeps the key", func() {
			persistErr = testutil.ErrDBUnexpected
			move()

			So(client.Exists(ctx, key).Val(), ShouldEqual, 1)
			So(client.Del(ctx, key).Err(), ShouldBeNil)
		})
	})
}
