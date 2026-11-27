package worker

import (
	"context"
	"testing"

	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

func newTestPreferencesWorker(row *testutil.MockRow, gotArgs *[]any) *EmailWorker[testPayload] {
	w := newTestEmailWorker()
	w.queryRunner = &testutil.MockQueryRunner{
		QueryRowFn: func(_ context.Context, _ string, args ...any) pgx.Row {
			*gotArgs = args
			return row
		},
	}

	return w
}

func TestEmailWorkerGetPreferences(t *testing.T) {
	Convey("Given an EmailWorker reading a user's email preferences", t, func() {
		var gotArgs []any

		Convey("A stored row is returned flag by flag, queried by the user id", func() {
			row := &testutil.MockRow{ScanFn: func(dest ...any) error {
				for i := range dest {
					*testutil.CastBool(dest[i], i) = i%2 == 0
				}
				return nil
			}}
			w := newTestPreferencesWorker(row, &gotArgs)

			got, err := w.getPreferences(context.Background(), "user-1")

			So(err, ShouldBeNil)
			So(gotArgs, ShouldResemble, []any{"user-1"})
			So(got, ShouldResemble, &notificationPreferences{
				EmailOnBookingConfirmed:   true,
				EmailOnReminder:           false,
				EmailOnNewContent:         true,
				EmailOnSupportReply:       false,
				EmailOnConsultationBooked: true,
				EmailOnSupportMessage:     false,
				EmailOnAnnouncement:       true,
				EmailOnFailedJob:          false,
				EmailOnBookingRescheduled: true,
				EmailOnBookingCancelled:   false,
			})
		})

		Convey("A user without a preferences row gets the column defaults: every email on", func() {
			row := &testutil.MockRow{ScanFn: func(...any) error { return pgx.ErrNoRows }}
			w := newTestPreferencesWorker(row, &gotArgs)

			got, err := w.getPreferences(context.Background(), "user-1")

			So(err, ShouldBeNil)
			So(got, ShouldResemble, defaultNotificationPreferences())
			So(got.EmailOnFailedJob, ShouldBeTrue)
		})

		Convey("Any other database error is wrapped with the event type", func() {
			row := &testutil.MockRow{ScanFn: func(...any) error { return testutil.ErrDBUnexpected }}
			w := newTestPreferencesWorker(row, &gotArgs)

			got, err := w.getPreferences(context.Background(), "user-1")

			So(got, ShouldBeNil)
			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "test.event: get notification preferences")
		})
	})
}
