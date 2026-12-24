//go:build integration

package metrics

import (
	"context"
	"fmt"
	"testing"
	"time"

	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	. "github.com/smartystreets/goconvey/convey"
)

func TestRedisQueues_Integration(t *testing.T) {
	Convey("Given a real Redis with a list of three messages", t, func() {
		client := testutil.NewTestRedisClient(t)
		queue := fmt.Sprintf("metrics.test.%d", time.Now().UnixNano())
		testutil.CleanupRedisKey(t, client, queue)
		So(client.RPush(context.Background(), queue, "a", "b", "c").Err(), ShouldBeNil)

		Convey("QueueLengths reports the list length and 0 for a list that does not exist", func() {
			lengths, err := RedisQueues{Client: client}.QueueLengths(context.Background(), []string{queue, queue + ".missing"})

			So(err, ShouldBeNil)
			So(lengths, ShouldResemble, map[string]int64{queue: 3, queue + ".missing": 0})
		})
	})
}

// scrapeBacklog registers a fresh collector (empty cache) on its own registry and returns that registry.
func scrapeBacklog(queues QueueSource, runner db.QueryRunner, names []string) *prometheus.Registry {
	reg := prometheus.NewRegistry()
	NewBacklogCollector(reg, queues, runner, names, nil)

	return reg
}

func TestBacklogCollector_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a real database and Redis", t, func() {
		client := testutil.NewTestRedisClient(t)
		queue := fmt.Sprintf("metrics.test.%d", time.Now().UnixNano())
		testutil.CleanupRedisKey(t, client, queue)
		So(client.RPush(context.Background(), queue, "a", "b").Err(), ShouldBeNil)

		Convey("The backlog query runs on the real schema, with no collection error", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				reg := scrapeBacklog(RedisQueues{Client: client}, tx, []string{queue})

				length, ok := testutil.MetricValue(t, reg, "queue_length", map[string]string{"queue": queue})
				So(ok, ShouldBeTrue)
				So(length, ShouldEqual, 2)
				for _, name := range []string{
					"outbox_pending", "outbox_oldest_pending_age_seconds", "failed_jobs_unresolved", "failed_jobs_oldest_age_seconds",
					"booking_reminders_late", "announcement_deliveries_pending",
				} {
					_, seen := testutil.MetricValue(t, reg, name, nil)
					So(seen, ShouldBeTrue)
				}
				So(testutil.MetricNames(t, reg)["metrics_collect_errors_total"], ShouldBeFalse)
			})
		})

		Convey("A pending outbox row and an unresolved failed job each raise their gauges by one", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				before := scrapeBacklog(RedisQueues{Client: client}, tx, []string{queue})
				outboxBefore, _ := testutil.MetricValue(t, before, "outbox_pending", nil)
				failedBefore, _ := testutil.MetricValue(t, before, "failed_jobs_unresolved", nil)

				_, err := tx.Exec(ctx, `INSERT INTO event_outbox (aggregate_type, aggregate_id, event_type, payload_json, available_at) VALUES ('booking', gen_random_uuid(), 'booking.user.created', '{}', now() - interval '5 minutes')`)
				So(err, ShouldBeNil)
				_, err = tx.Exec(ctx, `INSERT INTO failed_jobs (event_type, queue_name, payload_json, failed_at) VALUES ('booking.user.created', 'booking', '{}', now() - interval '10 minutes')`)
				So(err, ShouldBeNil)

				after := scrapeBacklog(RedisQueues{Client: client}, tx, []string{queue})
				outboxAfter, _ := testutil.MetricValue(t, after, "outbox_pending", nil)
				failedAfter, _ := testutil.MetricValue(t, after, "failed_jobs_unresolved", nil)
				outboxAge, _ := testutil.MetricValue(t, after, "outbox_oldest_pending_age_seconds", nil)
				failedAge, _ := testutil.MetricValue(t, after, "failed_jobs_oldest_age_seconds", nil)

				So(outboxAfter-outboxBefore, ShouldEqual, 1)
				So(failedAfter-failedBefore, ShouldEqual, 1)
				So(outboxAge, ShouldBeGreaterThanOrEqualTo, 300)
				So(failedAge, ShouldBeGreaterThanOrEqualTo, 600)
			})
		})
	})
}

func TestBacklogLateReminders_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given bookings of a client with a consultant", t, func() {
		client := testutil.NewTestRedisClient(t)

		lateReminders := func(tx pgx.Tx) float64 {
			reg := scrapeBacklog(RedisQueues{Client: client}, tx, nil)
			late, _ := testutil.MetricValue(t, reg, "booking_reminders_late", nil)

			return late
		}
		insertReminder := func(ctx context.Context, tx pgx.Tx, bookingID, recipientID, remindAt, sendUntil string) {
			_, err := tx.Exec(ctx, `INSERT INTO booking_reminders (booking_id, recipient_id, recipient_role, hours_before, remind_at, send_until)
				VALUES ($1, $2, 'client', 24, `+remindAt+`, `+sendUntil+`)`, bookingID, recipientID)
			So(err, ShouldBeNil)
		}

		Convey("Only a pending reminder of a confirmed booking that is overdue by 5+ minutes and still in its window counts", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				clientID, consultantID := testutil.InsertRandomTestUser(t, tx), testutil.InsertRandomTestUser(t, tx)
				confirmed := testutil.InsertTestConsultationBooking(t, tx, clientID, consultantID, "2031-05-01", "09:00", "confirmed")
				cancelled := testutil.InsertTestConsultationBooking(t, tx, clientID, consultantID, "2031-05-02", "09:00", "cancelled")
				before := lateReminders(tx)

				insertReminder(ctx, tx, cancelled, clientID, "now() - interval '1 hour'", "now() + interval '1 hour'")
				insertReminder(ctx, tx, confirmed, consultantID, "now() - interval '1 minute'", "now() + interval '1 hour'")
				insertReminder(ctx, tx, confirmed, clientID, "now() - interval '3 hours'", "now() - interval '1 hour'")
				So(lateReminders(tx)-before, ShouldEqual, 0)

				insertReminder(ctx, tx, confirmed, clientID, "now() - interval '1 hour'", "now() + interval '1 hour'")
				So(lateReminders(tx)-before, ShouldEqual, 1)
			})
		})

		Convey("A reminder to a deleted recipient is not late: the poller never sends it", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				clientID, consultantID := testutil.InsertRandomTestUser(t, tx), testutil.InsertRandomTestUser(t, tx)
				confirmed := testutil.InsertTestConsultationBooking(t, tx, clientID, consultantID, "2031-05-01", "09:00", "confirmed")
				before := lateReminders(tx)

				insertReminder(ctx, tx, confirmed, clientID, "now() - interval '1 hour'", "now() + interval '1 hour'")
				_, err := tx.Exec(ctx, `UPDATE users SET deleted_at = now() WHERE id = $1`, clientID)
				So(err, ShouldBeNil)

				So(lateReminders(tx)-before, ShouldEqual, 0)
			})
		})
	})
}

func TestBusinessCollector_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a real database", t, func() {
		Convey("The business query runs on the real schema and reports every kind of entity", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				reg := prometheus.NewRegistry()
				NewBusinessCollector(reg, tx, "Europe/Warsaw", nil)

				names := testutil.MetricNames(t, reg)
				for _, name := range []string{
					"business_bookings", "business_users", "business_courses", "business_articles", "business_consultation_slots_upcoming",
					"business_bookings_created_24h", "business_users_registered_24h",
				} {
					So(names[name], ShouldBeTrue)
				}
				So(names["metrics_collect_errors_total"], ShouldBeFalse)
			})
		})

		Convey("A new user raises the user counts and the registered-today number by one", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				// A fixed snapshot: parallel tests add and delete users in the same table.
				_, err := tx.Exec(ctx, "SET TRANSACTION ISOLATION LEVEL REPEATABLE READ")
				So(err, ShouldBeNil)

				newest := func() (total, today float64) {
					reg := prometheus.NewRegistry()
					NewBusinessCollector(reg, tx, "Europe/Warsaw", nil)
					for _, status := range businessStatuses["users"] {
						n, _ := testutil.MetricValue(t, reg, "business_users", map[string]string{"status": status})
						total += n
					}
					today, _ = testutil.MetricValue(t, reg, "business_users_registered_24h", nil)

					return total, today
				}
				totalBefore, todayBefore := newest()

				testutil.InsertRandomTestUser(t, tx)

				totalAfter, todayAfter := newest()
				So(totalAfter-totalBefore, ShouldEqual, 1)
				So(todayAfter-todayBefore, ShouldEqual, 1)
			})
		})

		Convey("A slot is upcoming by the schedule's wall clock, not the database session's", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				_, err := tx.Exec(ctx, "SET TRANSACTION ISOLATION LEVEL REPEATABLE READ")
				So(err, ShouldBeNil)

				upcoming := func() float64 {
					reg := prometheus.NewRegistry()
					NewBusinessCollector(reg, tx, "Europe/Warsaw", nil)
					n, _ := testutil.MetricValue(t, reg, "business_consultation_slots_upcoming", map[string]string{"status": "available"})

					return n
				}
				insert := func(offset string) {
					_, err := tx.Exec(ctx, `INSERT INTO consultation_slots (consultant_id, date, start_time, duration_minutes, status)
						SELECT $1, at::date, at::time, 120, 'available' FROM (SELECT (now() + $2::interval) AT TIME ZONE 'Europe/Warsaw') s(at)`,
						testutil.InsertRandomTestUser(t, tx), offset)
					So(err, ShouldBeNil)
				}
				before := upcoming()

				insert("-30 minutes")
				So(upcoming()-before, ShouldEqual, 0)

				insert("30 minutes")
				So(upcoming()-before, ShouldEqual, 1)
			})
		})
	})
}
