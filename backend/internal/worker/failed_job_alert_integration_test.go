//go:build integration

package worker

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	. "github.com/smartystreets/goconvey/convey"
)

type alertFixture struct {
	t                   *testing.T
	ctx                 context.Context
	tx                  pgx.Tx
	redis               *redis.Client
	alerter             *FailedJobAlerter
	admin, sub, blocked string
	plainUser           string
}

// newAlertFixture stores an admin, a subadmin, a blocked admin and a plain user, and marks every committed failed job
// as already reported and old, so the test counts only its own rows.
func newAlertFixture(ctx context.Context, t *testing.T, tx pgx.Tx) *alertFixture {
	t.Helper()

	f := &alertFixture{t: t, ctx: ctx, tx: tx, redis: testutil.NewTestRedisClient(t)}
	mk := func(role, status, name string) string {
		id := testutil.InsertRandomTestUser(t, tx)
		_, err := tx.Exec(ctx, `UPDATE users SET role = $2, status = $3 WHERE id = $1`, id, role, status)
		So(err, ShouldBeNil)
		insertUserProfile(ctx, t, tx, id, name)

		return id
	}
	f.admin, f.sub = mk("admin", "active", "Anna"), mk("subadmin", "active", "Ola")
	f.blocked, f.plainUser = mk("admin", "blocked", "Blocked"), mk("user", "active", "Bob")

	_, err := tx.Exec(ctx, `UPDATE failed_jobs SET alerted_at = now(), failed_at = now() - interval '1 day'`)
	So(err, ShouldBeNil)
	f.alerter = NewFailedJobAlerter(tx, testutil.NoopTransactor{}, events.NewOutboxWriterWithRunner(tx), f.redis, testutil.NewTestLogger())

	return f
}

func (f *alertFixture) failedJobs(eventType string, n int, message string) {
	for i := 0; i < n; i++ {
		testutil.InsertTestFailedJob(f.t, f.tx, eventType, "booking", message)
	}
}

func (f *alertFixture) outboxPayloads(eventType, recipient string) []string {
	rows, err := f.tx.Query(f.ctx, `SELECT payload_json::text FROM event_outbox WHERE event_type = $1 AND aggregate_id = $2 ORDER BY created_at`, eventType, recipient)
	So(err, ShouldBeNil)
	defer rows.Close()

	var got []string
	for rows.Next() {
		var payload string
		So(rows.Scan(&payload), ShouldBeNil)
		got = append(got, payload)
	}
	So(rows.Err(), ShouldBeNil)

	return got
}

func TestFailedJobDigest_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given new failed jobs and the admins of a real database", t, func() {
		Convey("The digest goes to each active admin and subadmin only, counting the reportable jobs per type", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				f := newAlertFixture(ctx, t, tx)
				f.failedJobs("booking.user.created", 3, "smtp timeout")
				f.failedJobs("user.blocked", 1, "smtp timeout")
				f.failedJobs(string(events.EventFailedJobDigest), 2, "the alert mail itself failed")

				So(f.alerter.SendDigest(ctx), ShouldBeNil)

				for _, id := range []string{f.admin, f.sub} {
					got := f.outboxPayloads(string(events.EventFailedJobDigest), id)
					So(got, ShouldHaveLength, 1)
					var payload events.FailedJobDigestPayload
					So(json.Unmarshal([]byte(got[0]), &payload), ShouldBeNil)
					So(payload.Total, ShouldEqual, 4)
					So(payload.Summary, ShouldEqual, "booking.user.created: 3\nuser.blocked: 1")
				}
				for _, id := range []string{f.blocked, f.plainUser} {
					So(f.outboxPayloads(string(events.EventFailedJobDigest), id), ShouldBeEmpty)
				}

				var unreported int
				So(tx.QueryRow(ctx, `SELECT count(*) FROM failed_jobs WHERE alerted_at IS NULL`).Scan(&unreported), ShouldBeNil)
				So(unreported, ShouldEqual, 0)
			})
		})

		Convey("A second digest with nothing new sends nothing", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				f := newAlertFixture(ctx, t, tx)
				f.failedJobs("booking.user.created", 1, "smtp timeout")
				So(f.alerter.SendDigest(ctx), ShouldBeNil)

				So(f.alerter.SendDigest(ctx), ShouldBeNil)

				So(f.outboxPayloads(string(events.EventFailedJobDigest), f.admin), ShouldHaveLength, 1)
			})
		})

		Convey("The CSV lists the reported jobs of the batch with the error text neutralized, and not the alert mails", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				f := newAlertFixture(ctx, t, tx)
				f.failedJobs("booking.user.created", 2, "=cmd()")
				f.failedJobs(string(events.EventFailedJobCritical), 1, "the alert mail itself failed")
				So(f.alerter.SendDigest(ctx), ShouldBeNil)
				var payload events.FailedJobDigestPayload
				So(json.Unmarshal([]byte(f.outboxPayloads(string(events.EventFailedJobDigest), f.admin)[0]), &payload), ShouldBeNil)

				paths, cleanup, err := failedJobsCSV(ctx, tx, payload)
				So(err, ShouldBeNil)
				defer cleanup()

				data, readErr := os.ReadFile(paths[0])
				So(readErr, ShouldBeNil)
				text := string(data)
				So(text, ShouldStartWith, "\ufeffid,event_type,queue_name,attempt_count,failed_at,resolved,error_message\n")
				So(text, ShouldContainSubstring, ",booking.user.created,booking,3,")
				So(text, ShouldContainSubstring, ",false,'=cmd()")
				So(text, ShouldNotContainSubstring, string(events.EventFailedJobCritical))
				So(strings.Count(text, "\n"), ShouldEqual, 3)
			})
		})
	})
}

func TestFailedJobCriticalAlerts_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given the failed jobs of a real database and Redis", t, func() {
		Convey("A burst of failures alerts the admins once per throttle window", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				f := newAlertFixture(ctx, t, tx)
				testutil.CleanupRedisKey(t, f.redis, redisKeyBurstAlert)
				f.failedJobs("booking.user.created", failedJobBurstThreshold, "smtp timeout")

				So(f.alerter.CheckBurst(ctx), ShouldBeNil)
				So(f.alerter.CheckBurst(ctx), ShouldBeNil)

				got := f.outboxPayloads(string(events.EventFailedJobCritical), f.admin)
				So(got, ShouldHaveLength, 1)
				var payload events.FailedJobCriticalPayload
				So(json.Unmarshal([]byte(got[0]), &payload), ShouldBeNil)
				So(payload.Reason, ShouldEqual, failedJobReasonBurst)
				So(payload.Detail, ShouldEqual, "20 failed jobs in the last 10 minutes")
				So(f.outboxPayloads(string(events.EventFailedJobCritical), f.sub), ShouldHaveLength, 1)
				So(f.outboxPayloads(string(events.EventFailedJobCritical), f.blocked), ShouldBeEmpty)
			})
		})

		Convey("Fewer failures than the threshold, and the alert mails themselves, raise no alert", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				f := newAlertFixture(ctx, t, tx)
				testutil.CleanupRedisKey(t, f.redis, redisKeyBurstAlert)
				f.failedJobs("booking.user.created", failedJobBurstThreshold-1, "smtp timeout")
				f.failedJobs(string(events.EventFailedJobDigest), 5, "the alert mail itself failed")

				So(f.alerter.CheckBurst(ctx), ShouldBeNil)

				So(f.outboxPayloads(string(events.EventFailedJobCritical), f.admin), ShouldBeEmpty)
			})
		})

		Convey("A failed alert releases its throttle key, so the next check can retry", func() {
			redis := testutil.NewTestRedisClient(t)
			testutil.CleanupRedisKey(t, redis, redisKeyBurstAlert)
			runner := &testutil.MockQueryRunner{
				QueryFn: func(_ context.Context, _ string, _ ...any) (pgx.Rows, error) { return nil, testutil.ErrDBUnexpected },
			}
			alerter := NewFailedJobAlerter(runner, testutil.NoopTransactor{}, testutil.NewNoopOutbox(), redis, testutil.NewTestLogger())

			err := alerter.alertCritical(context.Background(), redisKeyBurstAlert, failedJobReasonBurst, "detail")

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(redis.Exists(context.Background(), redisKeyBurstAlert).Val(), ShouldEqual, 0)
		})

		Convey("A worker panic alerts the admins once per worker and window", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				f := newAlertFixture(ctx, t, tx)
				name := "*worker.Poller[worker.IntegrationTest" + time.Now().Format("150405.000000") + "]"
				testutil.CleanupRedisKey(t, f.redis, redisKeyPanicAlert+name)

				f.alerter.WorkerPanicked(ctx, name)
				f.alerter.WorkerPanicked(ctx, name)

				got := f.outboxPayloads(string(events.EventFailedJobCritical), f.admin)
				So(got, ShouldHaveLength, 1)
				var payload events.FailedJobCriticalPayload
				So(json.Unmarshal([]byte(got[0]), &payload), ShouldBeNil)
				So(payload.Reason, ShouldEqual, failedJobReasonPanic)
				So(payload.Detail, ShouldEqual, "worker "+name+" panicked and was restarted")
			})
		})
	})
}
