package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

func TestSummarizeFailedJobs(t *testing.T) {
	Convey("Given the failed jobs grouped by event type", t, func() {
		Convey("The total sums the groups and each group gets one line, most frequent first as given", func() {
			total, summary := summarizeFailedJobs([]failedJobGroup{{eventType: "booking.user.created", count: 5}, {eventType: "user.blocked", count: 2}})

			So(total, ShouldEqual, 7)
			So(summary, ShouldEqual, "booking.user.created: 5\nuser.blocked: 2")
		})

		Convey("More than the line limit are folded into one closing line", func() {
			var groups []failedJobGroup
			for i := 0; i < failedJobSummaryLines+3; i++ {
				groups = append(groups, failedJobGroup{eventType: fmt.Sprintf("event.%d", i), count: 1})
			}

			total, summary := summarizeFailedJobs(groups)

			So(total, ShouldEqual, failedJobSummaryLines+3)
			So(strings.Split(summary, "\n"), ShouldHaveLength, failedJobSummaryLines+1)
			So(summary, ShouldEndWith, "and 3 more event types")
		})
	})
}

func TestNeutralizeCSVCell(t *testing.T) {
	Convey("Given a CSV cell", t, func() {
		for value, want := range map[string]string{
			"":                    "",
			"smtp timeout":        "smtp timeout",
			"=HYPERLINK(\"x\")":   "'=HYPERLINK(\"x\")",
			"+1":                  "'+1",
			"-1":                  "'-1",
			"@SUM(A1)":            "'@SUM(A1)",
			"\tcmd":               "'\tcmd",
			"a=b":                 "a=b",
			"error: =not a start": "error: =not a start",
		} {
			So(neutralizeCSVCell(value), ShouldEqual, want)
		}
	})
}

func TestWriteCSVFile(t *testing.T) {
	Convey("Given the records of a digest batch", t, func() {
		batch := time.Date(2031, 5, 1, 10, 30, 0, 0, time.UTC)
		paths, cleanup, err := writeCSVFile(batch, [][]string{{"id", "error_message"}, {"1", "boom, \"quoted\""}})

		So(err, ShouldBeNil)
		Reset(cleanup)
		So(paths, ShouldHaveLength, 1)
		So(paths[0], ShouldEndWith, "failed-jobs-2031-05-01T10-30.csv")

		Convey("The file is private, starts with a byte order mark and quotes the cells", func() {
			info, statErr := os.Stat(paths[0])
			So(statErr, ShouldBeNil)
			So(info.Mode().Perm(), ShouldEqual, os.FileMode(0o600))

			data, readErr := os.ReadFile(paths[0])
			So(readErr, ShouldBeNil)
			So(string(data), ShouldEqual, "\ufeffid,error_message\n1,\"boom, \"\"quoted\"\"\"\n")
		})

		Convey("Cleanup removes the file and its directory", func() {
			cleanup()

			_, statErr := os.Stat(paths[0])
			So(os.IsNotExist(statErr), ShouldBeTrue)
		})
	})
}

type batchRow struct {
	id, eventType, queue, message string
	attempts                      int
	failedAt                      time.Time
	resolved                      bool
}

func batchRows(rows ...batchRow) *testutil.MockRows {
	mock := &testutil.MockRows{}
	for _, r := range rows {
		mock.Rows = append(mock.Rows, &testutil.MockRow{ScanFn: func(dest ...any) error {
			*testutil.CastStr(dest[0], 0), *testutil.CastStr(dest[1], 1), *testutil.CastStr(dest[2], 2) = r.id, r.eventType, r.queue
			*testutil.CastInt(dest[3], 3) = r.attempts
			*testutil.CastTime(dest[4], 4) = r.failedAt
			*testutil.CastBool(dest[5], 5) = r.resolved
			*testutil.CastStr(dest[6], 6) = r.message
			return nil
		}})
	}

	return mock
}

func TestFailedJobsCSV(t *testing.T) {
	batch := time.Date(2031, 5, 1, 10, 30, 0, 123000, time.UTC)
	payload := events.FailedJobDigestPayload{BatchID: batch.Format(time.RFC3339Nano)}

	Convey("Given the digest payload of a batch", t, func() {
		Convey("An unparsable batch id fails before any query", func() {
			_, _, err := failedJobsCSV(context.Background(), &testutil.MockQueryRunner{}, events.FailedJobDigestPayload{BatchID: "yesterday"})

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "batch id")
		})

		Convey("A failing query is wrapped", func() {
			_, _, err := failedJobsCSV(context.Background(), &testutil.MockQueryRunner{QueryFn: testutil.AlwaysFailsQuery}, payload)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "query")
		})

		Convey("A row that fails to scan is wrapped", func() {
			runner := &testutil.MockQueryRunner{QueryFn: func(context.Context, string, ...any) (pgx.Rows, error) {
				return &testutil.MockRows{Rows: []*testutil.MockRow{{ScanFn: func(...any) error { return testutil.ErrDBUnexpected }}}}, nil
			}}

			_, _, err := failedJobsCSV(context.Background(), runner, payload)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "scan")
		})

		Convey("An error after the rows is wrapped", func() {
			runner := &testutil.MockQueryRunner{QueryFn: func(context.Context, string, ...any) (pgx.Rows, error) {
				return &testutil.MockRows{RowsErr: testutil.ErrDBUnexpected}, nil
			}}

			_, _, err := failedJobsCSV(context.Background(), runner, payload)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "rows")
		})

		Convey("The rows of the batch become a CSV with a neutralized error text, queried by batch time", func() {
			var gotArgs []any
			runner := &testutil.MockQueryRunner{QueryFn: func(_ context.Context, _ string, args ...any) (pgx.Rows, error) {
				gotArgs = args
				return batchRows(
					batchRow{"id-1", "booking.user.created", "booking", "=cmd()", 3, batch, false},
					batchRow{"id-2", "user.blocked", "email", "smtp timeout", 6, batch, true},
				), nil
			}}

			paths, cleanup, err := failedJobsCSV(context.Background(), runner, payload)
			So(err, ShouldBeNil)
			defer cleanup()

			So(gotArgs[0], ShouldEqual, batch)
			So(gotArgs[1], ShouldResemble, failedJobAlertEvents)
			data, readErr := os.ReadFile(paths[0])
			So(readErr, ShouldBeNil)
			So(string(data), ShouldEqual, "\ufeffid,event_type,queue_name,attempt_count,failed_at,resolved,error_message\n"+
				"id-1,booking.user.created,booking,3,2031-05-01T10:30:00Z,false,'=cmd()\n"+
				"id-2,user.blocked,email,6,2031-05-01T10:30:00Z,true,smtp timeout\n")
		})
	})
}

type digestFixture struct {
	alerter *FailedJobAlerter
	emits   [][]any
	claims  []failedJobGroup
	admins  []alertRecipient
	claimEr error
	adminEr error
}

func claimRows(groups []failedJobGroup) *testutil.MockRows {
	rows := &testutil.MockRows{}
	for _, g := range groups {
		rows.Rows = append(rows.Rows, &testutil.MockRow{ScanFn: func(dest ...any) error {
			*testutil.CastStr(dest[0], 0), *testutil.CastInt(dest[1], 1), *testutil.CastTime(dest[2], 2) = g.eventType, g.count, g.batch
			return nil
		}})
	}

	return rows
}

func recipientRows(admins []alertRecipient) *testutil.MockRows {
	rows := &testutil.MockRows{}
	for _, a := range admins {
		rows.Rows = append(rows.Rows, &testutil.MockRow{ScanFn: func(dest ...any) error {
			*testutil.CastStr(dest[0], 0), *testutil.CastStr(dest[1], 1), *testutil.CastStr(dest[2], 2) = a.id, a.email, a.name
			return nil
		}})
	}

	return rows
}

func newDigestFixture() *digestFixture {
	f := &digestFixture{}
	batch := time.Date(2031, 5, 1, 10, 30, 0, 0, time.UTC)
	f.claims = []failedJobGroup{{eventType: "booking.user.created", count: 5, batch: batch}, {eventType: "user.blocked", count: 2, batch: batch}}
	f.admins = []alertRecipient{{id: "admin-1", email: "a1@example.com", name: "Anna"}, {id: "admin-2", email: "a2@example.com", name: "Ola"}}

	runner := &testutil.MockQueryRunner{QueryFn: func(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
		if sql == queryClaimFailedJobs {
			if f.claimEr != nil {
				return nil, f.claimEr
			}

			return claimRows(f.claims), nil
		}
		if f.adminEr != nil {
			return nil, f.adminEr
		}

		return recipientRows(f.admins), nil
	}}
	f.alerter = NewFailedJobAlerter(runner, testutil.NoopTransactor{}, testutil.NewRecordingOutbox(&f.emits), testutil.UnreachableRedis(), testutil.NewTestLogger())

	return f
}

func emittedDigest(call []any) (aggregateID string, eventType events.EventType, payload events.FailedJobDigestPayload) {
	id, okID := call[1].(string)
	kind, okKind := call[2].(string)
	data, okData := call[3].(string)
	if !okID || !okKind || !okData {
		panic("emittedDigest: unexpected outbox Exec args")
	}
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		panic(err)
	}

	return id, events.EventType(kind), payload
}

func TestSendDigest(t *testing.T) {
	Convey("Given failed jobs reported to nobody yet and two admins", t, func() {
		f := newDigestFixture()

		Convey("Each admin gets one digest event with the total, the per type lines and the batch", func() {
			So(f.alerter.SendDigest(context.Background()), ShouldBeNil)
			So(f.emits, ShouldHaveLength, 2)

			aggregate, eventType, first := emittedDigest(f.emits[0])
			So(aggregate, ShouldEqual, "admin-1")
			So(eventType, ShouldEqual, events.EventFailedJobDigest)
			So(first, ShouldResemble, events.FailedJobDigestPayload{
				RecipientID: "admin-1", AdminName: "Anna", Email: "a1@example.com",
				BatchID: "2031-05-01T10:30:00Z", Total: 7, Summary: "booking.user.created: 5\nuser.blocked: 2",
			})
			_, _, second := emittedDigest(f.emits[1])
			So(second.RecipientID, ShouldEqual, "admin-2")
		})

		Convey("Nothing new means no email", func() {
			f.claims = nil

			So(f.alerter.SendDigest(context.Background()), ShouldBeNil)
			So(f.emits, ShouldBeEmpty)
		})

		Convey("Without an active admin the digest fails, so the claim is rolled back and retried next time", func() {
			f.admins = nil

			err := f.alerter.SendDigest(context.Background())

			So(errors.Is(err, errNoAlertRecipients), ShouldBeTrue)
			So(f.emits, ShouldBeEmpty)
		})

		Convey("A failing claim or recipient query is wrapped", func() {
			f.claimEr = testutil.ErrDBUnexpected
			So(f.alerter.SendDigest(context.Background()), ShouldWrap, testutil.ErrDBUnexpected)

			f.claimEr, f.adminEr = nil, testutil.ErrDBUnexpected
			So(f.alerter.SendDigest(context.Background()), ShouldWrap, testutil.ErrDBUnexpected)
		})

		Convey("A failing outbox write fails the digest", func() {
			f.alerter.outbox = testutil.NewFailingOutbox(testutil.ErrDBUnexpected)

			err := f.alerter.SendDigest(context.Background())

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "worker.SendDigest")
		})
	})
}

func TestCheckBurst(t *testing.T) {
	Convey("Given the count of recent failed jobs", t, func() {
		count := func(n int, err error) *FailedJobAlerter {
			runner := &testutil.MockQueryRunner{QueryRowFn: func(context.Context, string, ...any) pgx.Row {
				return &testutil.MockRow{ScanFn: func(dest ...any) error {
					if err != nil {
						return err
					}
					*testutil.CastInt(dest[0], 0) = n
					return nil
				}}
			}}

			return NewFailedJobAlerter(runner, testutil.NoopTransactor{}, testutil.NewNoopOutbox(), testutil.UnreachableRedis(), testutil.NewTestLogger())
		}

		Convey("Below the threshold nothing is sent and Redis is not touched", func() {
			So(count(failedJobBurstThreshold-1, nil).CheckBurst(context.Background()), ShouldBeNil)
		})

		Convey("A failing count is wrapped", func() {
			err := count(0, testutil.ErrDBUnexpected).CheckBurst(context.Background())

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "worker.CheckBurst")
		})

		Convey("At the threshold the alert needs Redis for its throttle, so an unreachable Redis is an error", func() {
			err := count(failedJobBurstThreshold, nil).CheckBurst(context.Background())

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "throttle")
		})
	})
}

func TestWorkerPanickedLogsAFailureToAlert(t *testing.T) {
	Convey("Given an unreachable Redis", t, func() {
		alerter := NewFailedJobAlerter(&testutil.MockQueryRunner{}, testutil.NoopTransactor{}, testutil.NewNoopOutbox(), testutil.UnreachableRedis(), testutil.NewTestLogger())

		Convey("The panic alert only logs its failure and does not panic", func() {
			// Nothing to assert beyond "this does not panic": the throttle error is only logged.
			alerter.WorkerPanicked(context.Background(), "*worker.Poller[worker.OutboxPoller]")
		})
	})
}

func TestNewFailedJobScheduledWorkers(t *testing.T) {
	Convey("Given an alerter", t, func() {
		alerter := NewFailedJobAlerter(&testutil.MockQueryRunner{}, testutil.NoopTransactor{}, testutil.NewNoopOutbox(), testutil.UnreachableRedis(), testutil.NewTestLogger())

		Convey("The digest worker runs on the given interval and the burst check every minute", func() {
			digest := NewFailedJobDigestWorker(testutil.NewTestLogger(), 3*time.Hour, alerter)
			burst := NewFailedJobBurstWorker(testutil.NewTestLogger(), alerter)

			So(digest.interval, ShouldEqual, 3*time.Hour)
			So(digest.workerName, ShouldEqual, "failed_job_digest")
			So(burst.interval, ShouldEqual, time.Minute)
			So(burst.workerName, ShouldEqual, "failed_job_burst")
		})
	})
}

func validFailedJobDigest() events.FailedJobDigestPayload {
	return events.FailedJobDigestPayload{
		RecipientID: "admin-1", AdminName: "Anna", Email: "a1@example.com",
		BatchID: "2031-05-01T10:30:00Z", Total: 7, Summary: "booking.user.created: 5\nuser.blocked: 2",
	}
}

func TestFailedJobDigestEmailWorker(t *testing.T) {
	runEmailWorkerCase(t, "email_failed_job_digest", emailWorkerCase[events.FailedJobDigestPayload]{
		worker:      NewFailedJobDigestEmail(EmailDeps{Logger: testutil.NewTestLogger(), BaseURL: testBaseURL}),
		valid:       validFailedJobDigest(),
		invalid:     events.FailedJobDigestPayload{},
		wantMissing: []string{"RecipientID", "AdminName", "Email", "BatchID", "Total", "Summary"},
		wantKey:     "processed:email_failed_job_digest:admin-1:2031-05-01T10:30:00Z",
		wantData:    map[string]string{"name": "Anna", "total": "7", "summary": "booking.user.created: 5\nuser.blocked: 2"},
		wantTo:      "a1@example.com",
	})
}

func TestFailedJobCriticalEmailWorker(t *testing.T) {
	runEmailWorkerCase(t, "email_failed_job_critical", emailWorkerCase[events.FailedJobCriticalPayload]{
		worker: NewFailedJobCriticalEmail(EmailDeps{Logger: testutil.NewTestLogger(), BaseURL: testBaseURL}),
		valid: events.FailedJobCriticalPayload{
			RecipientID: "admin-1", AdminName: "Anna", Email: "a1@example.com",
			Reason: failedJobReasonBurst, Detail: "20 failed jobs in the last 10 minutes", OccurredAt: "2031-05-01T10:30:00Z",
		},
		invalid:     events.FailedJobCriticalPayload{},
		wantMissing: []string{"RecipientID", "AdminName", "Email", "Reason", "Detail", "OccurredAt"},
		wantKey:     "processed:email_failed_job_critical:admin-1:failure_burst:20 failed jobs in the last 10 minutes:2031-05-01T10:30:00Z",
		wantData: map[string]string{
			"name": "Anna", "reason": "a burst of failed jobs", "detail": "20 failed jobs in the last 10 minutes", "occurred_at": "2031-05-01T10:30:00Z",
		},
		wantTo: "a1@example.com",
	})
}

func TestCriticalReasonTitle(t *testing.T) {
	Convey("Given a critical alert reason", t, func() {
		So(criticalReasonTitle(failedJobReasonPanic), ShouldEqual, "a worker panicked")
		So(criticalReasonTitle(failedJobReasonBurst), ShouldEqual, "a burst of failed jobs")
		So(criticalReasonTitle("something_new"), ShouldEqual, "something_new")
	})
}
