package worker

import (
	"context"
	"strings"
	"testing"

	"learnflow_backend/internal/shared/mailer"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

type execCall struct {
	sql  string
	args []any
}

// notificationFixture is an EmailWorker with the notification flow on, a scripted preferences row and recorded side effects.
type notificationFixture struct {
	w        *EmailWorker[testPayload]
	optedIn  bool
	prefsErr error
	sendErr  error
	sent     int
	execs    []execCall
}

func newNotificationFixture() *notificationFixture {
	f := &notificationFixture{optedIn: true}
	runner := &testutil.MockQueryRunner{
		QueryRowFn: func(_ context.Context, _ string, _ ...any) pgx.Row {
			return &testutil.MockRow{ScanFn: func(dest ...any) error {
				if f.prefsErr != nil {
					return f.prefsErr
				}
				for i := range dest {
					*testutil.CastBool(dest[i], i) = f.optedIn
				}
				return nil
			}}
		},
		ExecFn: func(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
			f.execs = append(f.execs, execCall{sql: sql, args: args})
			return pgconn.CommandTag{}, nil
		},
	}

	w := newTestEmailWorker()
	w.queryRunner = runner
	w.dlq = NewDLQ(runner, w.logger)
	w.redisClient = testutil.UnreachableRedis()
	w.mailer = &mockMailer{send: func(string, any, mailer.CCUser, []string) error {
		f.sent++
		return f.sendErr
	}}
	w.cfg.NotificationKind = "support_message_admin"
	w.cfg.RecipientID = func(p testPayload) string { return p.Value }
	w.cfg.PrefField = func(p *notificationPreferences) bool { return p.EmailOnSupportMessage }
	f.w = w

	return f
}

// notificationRecords returns the args of every INSERT INTO notifications.
func (f *notificationFixture) notificationRecords() [][]any {
	var records [][]any
	for _, c := range f.execs {
		if strings.Contains(c.sql, "INSERT INTO notifications") {
			records = append(records, c.args)
		}
	}
	return records
}

func TestEmailWorkerNotificationFlow(t *testing.T) {
	Convey("Given an EmailWorker with the notification flow on", t, func() {
		f := newNotificationFixture()
		payload := testPayload{Value: "user-1"}

		Convey("An opted-in recipient gets the email and a sent record with sent_at", func() {
			f.w.processAndHandleFailure(context.Background(), &payload, "key")

			So(f.sent, ShouldEqual, 1)
			records := f.notificationRecords()
			So(records, ShouldHaveLength, 1)
			So(records[0][0], ShouldEqual, "user-1")
			So(records[0][1], ShouldEqual, "support_message_admin")
			So(records[0][2], ShouldEqual, deliverySent)
			So(records[0][3], ShouldEqual, `{"value":"user-1"}`)
			So(records[0][4], ShouldNotBeNil)
		})

		Convey("An opted-out recipient gets no email, only a skipped record without sent_at", func() {
			f.optedIn = false

			f.w.processAndHandleFailure(context.Background(), &payload, "key")

			So(f.sent, ShouldEqual, 0)
			records := f.notificationRecords()
			So(records, ShouldHaveLength, 1)
			So(records[0][2], ShouldEqual, deliverySkipped)
			So(records[0][4], ShouldBeNil)
		})

		Convey("A send that keeps failing is recorded as failed and written to the DLQ", func() {
			f.sendErr = testutil.ErrDBUnexpected
			ctx, cancel := context.WithCancel(context.Background())
			cancel() // a cancelled ctx stops retry.Do after the first attempt instead of waiting out the backoff

			f.w.processAndHandleFailure(ctx, &payload, "key")

			So(f.sent, ShouldEqual, 1)
			records := f.notificationRecords()
			So(records, ShouldHaveLength, 1)
			So(records[0][2], ShouldEqual, deliveryFailed)
			So(f.execs, ShouldHaveLength, 2)
			So(f.execs[1].sql, ShouldContainSubstring, "failed_jobs")
		})

		Convey("When the preferences cannot be read, nothing is sent and the payload goes to the DLQ for a retry", func() {
			f.prefsErr = testutil.ErrDBUnexpected

			f.w.processAndHandleFailure(context.Background(), &payload, "key")

			So(f.sent, ShouldEqual, 0)
			So(f.execs[len(f.execs)-1].sql, ShouldContainSubstring, "failed_jobs")
		})
	})
}

func TestEmailWorkerMandatoryNotification(t *testing.T) {
	Convey("Given an EmailWorker that records notifications but has no PrefField", t, func() {
		f := newNotificationFixture()
		f.w.cfg.PrefField = nil
		payload := testPayload{Value: "user-1"}

		Convey("The email goes out and is recorded as sent without reading preferences", func() {
			f.prefsErr = testutil.ErrDBUnexpected

			f.w.processAndHandleFailure(context.Background(), &payload, "key")

			So(f.sent, ShouldEqual, 1)
			records := f.notificationRecords()
			So(records, ShouldHaveLength, 1)
			So(records[0][2], ShouldEqual, deliverySent)
		})

		Convey("A recipient who opted out of everything still gets the email, and no skipped record is written", func() {
			f.optedIn = false

			f.w.processAndHandleFailure(context.Background(), &payload, "key")

			So(f.sent, ShouldEqual, 1)
			for _, record := range f.notificationRecords() {
				So(record[2], ShouldNotEqual, deliverySkipped)
			}
		})
	})
}

func TestEmailWorkerWithoutNotificationFlow(t *testing.T) {
	Convey("Given an account EmailWorker without NotificationKind", t, func() {
		f := newNotificationFixture()
		f.w.cfg.NotificationKind = ""
		f.w.queryRunner = &testutil.MockQueryRunner{} // any preferences read or notifications insert would panic
		payload := testPayload{Value: "user-1"}

		Convey("It sends without reading preferences and records nothing", func() {
			f.w.processAndHandleFailure(context.Background(), &payload, "key")

			So(f.sent, ShouldEqual, 1)
			So(f.execs, ShouldBeEmpty)
		})
	})
}
