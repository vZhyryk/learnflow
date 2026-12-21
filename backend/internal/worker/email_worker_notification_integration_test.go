//go:build integration

package worker

import (
	"context"
	"testing"

	"learnflow_backend/internal/shared/mailer"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

func TestEmailWorkerNotificationFlow_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given an EmailWorker with the notification flow on, backed by real Postgres", t, func() {
		Convey("An opted-out user gets a skipped record, a user without a preferences row gets the email and a sent record", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				optedOut := testutil.InsertRandomTestUser(t, tx)
				noRow := testutil.InsertRandomTestUser(t, tx)
				_, err := tx.Exec(ctx, `INSERT INTO notification_preferences (user_id, email_on_support_message) VALUES ($1, false)`, optedOut)
				So(err, ShouldBeNil)

				sent := 0
				w := newTestEmailWorker()
				w.queryRunner = tx
				w.dlq = NewDLQ(tx, w.logger)
				w.redisClient = testutil.UnreachableRedis()
				w.mailer = &mockMailer{send: func(string, any, mailer.CCUser, []string) error {
					sent++
					return nil
				}}
				w.cfg.NotificationKind = "support_message_admin"
				w.cfg.RecipientID = func(p testPayload) string { return p.Value }
				w.cfg.PrefField = func(p *notificationPreferences) bool { return p.EmailOnSupportMessage }

				w.processAndHandleFailure(ctx, &testPayload{Value: optedOut}, "key-1")
				w.processAndHandleFailure(ctx, &testPayload{Value: noRow}, "key-2")

				So(sent, ShouldEqual, 1)
				status := func(userID string) (deliveryStatus string, hasSentAt bool) {
					So(tx.QueryRow(ctx,
						`SELECT delivery_status, sent_at IS NOT NULL FROM notifications WHERE user_id = $1 AND kind = 'support_message_admin' AND channel = 'email'`,
						userID).Scan(&deliveryStatus, &hasSentAt), ShouldBeNil)
					return deliveryStatus, hasSentAt
				}
				skipped, skippedSentAt := status(optedOut)
				So(skipped, ShouldEqual, "skipped")
				So(skippedSentAt, ShouldBeFalse)
				delivered, deliveredSentAt := status(noRow)
				So(delivered, ShouldEqual, "sent")
				So(deliveredSentAt, ShouldBeTrue)
			})
		})
	})
}

func TestEmailWorkerNotificationFailedSend_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given an EmailWorker whose sends keep failing, backed by real Postgres", t, func() {
		Convey("The email is recorded as failed without sent_at and the payload lands in failed_jobs", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				userID := testutil.InsertRandomTestUser(t, tx)
				w := newTestEmailWorker()
				w.queryRunner = tx
				w.dlq = NewDLQ(tx, w.logger)
				w.redisClient = testutil.UnreachableRedis()
				w.mailer = &mockMailer{send: func(string, any, mailer.CCUser, []string) error { return testutil.ErrDBUnexpected }}
				w.cfg.NotificationKind = "support_message_admin"
				w.cfg.RecipientID = func(p testPayload) string { return p.Value }
				w.cfg.PrefField = func(p *notificationPreferences) bool { return p.EmailOnSupportMessage }
				// A cancelled ctx stops retry.Do after one attempt; moveToDLQ then writes on a fresh context.
				sendCtx, cancel := context.WithCancel(ctx)
				cancel()

				w.processAndHandleFailure(sendCtx, &testPayload{Value: userID}, "key")

				var status string
				var hasSentAt bool
				So(tx.QueryRow(ctx,
					`SELECT delivery_status, sent_at IS NOT NULL FROM notifications WHERE user_id = $1 AND kind = 'support_message_admin'`,
					userID).Scan(&status, &hasSentAt), ShouldBeNil)
				So(status, ShouldEqual, "failed")
				So(hasSentAt, ShouldBeFalse)
				So(testutil.CountRows(t, tx,
					`SELECT COUNT(*) FROM failed_jobs WHERE event_type = $1 AND payload_json->>'value' = $2`,
					w.cfg.EventType, userID), ShouldEqual, 1)
			})
		})
	})
}
