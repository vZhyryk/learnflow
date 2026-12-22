package consultationsrepository

import (
	"context"
	"testing"
	"time"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

type execCall struct {
	sql  string
	args []any
}

func recordingExec(calls *[]execCall, failAt int) *testutil.MockQueryRunner {
	return &testutil.MockQueryRunner{
		ExecFn: func(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
			*calls = append(*calls, execCall{sql: sql, args: args})
			if len(*calls) == failAt {
				return pgconn.CommandTag{}, testutil.ErrDBUnexpected
			}

			return pgconn.NewCommandTag("OK"), nil
		},
	}
}

func TestReplaceReminders(t *testing.T) {
	remindAt := time.Date(2031, 5, 1, 9, 0, 0, 0, time.UTC)
	plans := []consultationsdomain.ReminderPlan{
		{HoursBefore: 24, RemindAt: remindAt, SendUntil: remindAt.Add(12 * time.Hour)},
		{HoursBefore: 3, RemindAt: remindAt.Add(21 * time.Hour), SendUntil: remindAt.Add(23 * time.Hour)},
	}

	Convey("Given a booking with two reminders to plan", t, func() {
		var calls []execCall

		Convey("The pending reminders are dropped, then both are planned for the client and the consultant", func() {
			err := newTestRepo(recordingExec(&calls, 0)).ReplaceReminders(context.Background(), "booking-1", "client-1", "consultant-1", plans)

			So(err, ShouldBeNil)
			So(calls, ShouldHaveLength, 2)
			So(calls[0].sql, ShouldEqual, deletePendingRemindersSQL)
			So(calls[0].args, ShouldResemble, []any{"booking-1"})
			So(calls[1].sql, ShouldEqual, insertRemindersSQL)
			So(calls[1].args, ShouldResemble, []any{
				"booking-1",
				[]string{"client-1", "consultant-1"},
				[]string{consultationsdomain.ReminderRoleClient, consultationsdomain.ReminderRoleConsultant},
				[]int{24, 3},
				[]time.Time{plans[0].RemindAt, plans[1].RemindAt},
				[]time.Time{plans[0].SendUntil, plans[1].SendUntil},
			})
		})

		Convey("Without plans only the pending reminders are dropped", func() {
			err := newTestRepo(recordingExec(&calls, 0)).ReplaceReminders(context.Background(), "booking-1", "client-1", "consultant-1", nil)

			So(err, ShouldBeNil)
			So(calls, ShouldHaveLength, 1)
			So(calls[0].sql, ShouldEqual, deletePendingRemindersSQL)
		})

		Convey("When dropping fails, nothing is planned", func() {
			err := newTestRepo(recordingExec(&calls, 1)).ReplaceReminders(context.Background(), "booking-1", "client-1", "consultant-1", plans)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "repository.ReplaceReminders")
			So(calls, ShouldHaveLength, 1)
		})

		Convey("When planning fails, the error is wrapped", func() {
			err := newTestRepo(recordingExec(&calls, 2)).ReplaceReminders(context.Background(), "booking-1", "client-1", "consultant-1", plans)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "repository.ReplaceReminders")
		})
	})
}

func TestCancelReminders(t *testing.T) {
	Convey("Given a booking", t, func() {
		var calls []execCall

		Convey("Its pending reminders are dropped", func() {
			So(newTestRepo(recordingExec(&calls, 0)).CancelReminders(context.Background(), "booking-1"), ShouldBeNil)

			So(calls, ShouldHaveLength, 1)
			So(calls[0].sql, ShouldEqual, deletePendingRemindersSQL)
			So(calls[0].args, ShouldResemble, []any{"booking-1"})
		})

		Convey("When the database fails, the error is wrapped", func() {
			err := newTestRepo(recordingExec(&calls, 1)).CancelReminders(context.Background(), "booking-1")

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "repository.CancelReminders")
		})
	})
}
