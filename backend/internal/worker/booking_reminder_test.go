package worker

import (
	"encoding/json"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"
)

func fakeReminderScan(role string, scheduledAt time.Time, durationMinutes int) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[0], 0) = "reminder-1"
		*testutil.CastStr(dest[1], 1) = "recipient-1"
		*testutil.CastStr(dest[2], 2) = role
		*testutil.CastInt(dest[3], 3) = 24
		*testutil.CastStr(dest[4], 4) = "booking-1"
		*testutil.CastTime(dest[5], 5) = scheduledAt
		*testutil.CastInt(dest[6], 6) = durationMinutes
		*testutil.CastStr(dest[7], 7) = "recipient@example.com"
		*testutil.CastStr(dest[8], 8) = "Own"
		*testutil.CastStr(dest[9], 9) = "Other Person"
		return nil
	}
}

func TestScanBookingReminder(t *testing.T) {
	warsaw, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		t.Fatal(err)
	}
	scheduledAt := time.Date(2031, 5, 1, 8, 0, 0, 0, time.UTC)
	scan := bookingReminderScanner(warsaw)

	Convey("Given a due reminder row", t, func() {
		Convey("When the row fails to scan", func() {
			_, err := scan(&testutil.MockRow{ScanFn: func(_ ...any) error { return testutil.ErrDBUnexpected }})

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
		})

		Convey("When the duration is invalid", func() {
			_, err := scan(&testutil.MockRow{ScanFn: fakeReminderScan("client", scheduledAt, -1)})

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "worker.bookingReminderScanner")
		})

		Convey("For the client it becomes the user reminder: own first name, the consultant's full name", func() {
			entry, err := scan(&testutil.MockRow{ScanFn: fakeReminderScan("client", scheduledAt, 90)})

			So(err, ShouldBeNil)
			So(entry.ID, ShouldEqual, "reminder-1")
			So(entry.EventType, ShouldEqual, events.EventBookingUserReminder)

			var payload events.BookingReminderPayload
			So(json.Unmarshal([]byte(entry.PayloadJSON), &payload), ShouldBeNil)
			So(payload, ShouldResemble, events.BookingReminderPayload{
				RecipientID: "recipient-1", BookingID: "booking-1", ClientName: "Own", ConsultantName: "Other Person",
				Start: "2031-05-01 10:00 (Europe/Warsaw)", Duration: "01:30", HoursBefore: 24, Email: "recipient@example.com",
			})
		})

		Convey("For the consultant it becomes the admin reminder: own first name, the client's full name", func() {
			entry, err := scan(&testutil.MockRow{ScanFn: fakeReminderScan("consultant", scheduledAt, 60)})

			So(err, ShouldBeNil)
			So(entry.EventType, ShouldEqual, events.EventBookingAdminReminder)

			var payload events.BookingReminderPayload
			So(json.Unmarshal([]byte(entry.PayloadJSON), &payload), ShouldBeNil)
			So(payload.ConsultantName, ShouldEqual, "Own")
			So(payload.ClientName, ShouldEqual, "Other Person")
		})
	})
}

func TestNewBookingReminderPoller(t *testing.T) {
	Convey("Given a NewBookingReminderPoller", t, func() {
		p := NewBookingReminderPoller(&testutil.MockQueryRunner{}, nil, testutil.NewTestLogger(), testutil.NoopTransactor{}, time.UTC)

		Convey("It polls every minute with the reminder queries", func() {
			So(p.sqlList.selectSQL, ShouldEqual, querySelectBookingReminders)
			So(p.sqlList.markSuccessSQL, ShouldEqual, queryMarkBookingReminderSent)
			So(p.sqlList.markFailedSQL, ShouldEqual, queryMarkBookingReminderFailed)
			So(p.pollInterval, ShouldEqual, time.Minute)
			So(p.maxAttemptsCount, ShouldEqual, 3)
		})
	})
}

func TestNewBookingReminderCleanupWorker(t *testing.T) {
	Convey("Given a NewBookingReminderCleanupWorker", t, func() {
		w := NewBookingReminderCleanupWorker(&testutil.MockQueryRunner{}, testutil.NewTestLogger(), 24*time.Hour)

		Convey("It deletes reminders a week past their send_until and carries its own name", func() {
			So(w.cleanUpQuery, ShouldEqual, queryDeleteBookingReminders)
			So(w.cleanUpQuery, ShouldContainSubstring, "send_until < now() - interval '7 days'")
			So(w.workerName, ShouldEqual, "booking_reminder_cleanup")
		})
	})
}

func validBookingReminder() events.BookingReminderPayload {
	return events.BookingReminderPayload{
		RecipientID: "user-1", BookingID: "booking-1", ClientName: "Bob", ConsultantName: "Anna Nowak",
		Start: "2031-05-01 10:00 (Europe/Warsaw)", Duration: "01:00", HoursBefore: 24, Email: "bob@example.com",
	}
}

var bookingReminderMissingFields = []string{"RecipientID", "BookingID", "ConsultantName", "ClientName", "Email", "Start", "Duration", "HoursBefore"}

func TestBookingReminderUserWorker(t *testing.T) {
	runEmailWorkerCase(t, "email_booking_reminder_user", emailWorkerCase[events.BookingReminderPayload]{
		worker:      NewBookingReminderUser(EmailDeps{Logger: testutil.NewTestLogger(), BaseURL: testBaseURL}),
		valid:       validBookingReminder(),
		invalid:     events.BookingReminderPayload{},
		wantMissing: bookingReminderMissingFields,
		wantKey:     "processed:email_booking_reminder_user:booking-1:user-1:24:2031-05-01 10:00 (Europe/Warsaw)",
		wantData: map[string]string{
			"name": "Bob", "consultant_name": "Anna Nowak", "start": "2031-05-01 10:00 (Europe/Warsaw)", "duration": "01:00", "hours": "24",
		},
		wantTo: "bob@example.com",
	})
}

func TestBookingReminderAdminWorker(t *testing.T) {
	runEmailWorkerCase(t, "email_booking_reminder_admin", emailWorkerCase[events.BookingReminderPayload]{
		worker:      NewBookingReminderAdmin(EmailDeps{Logger: testutil.NewTestLogger(), BaseURL: testBaseURL}),
		valid:       validBookingReminder(),
		invalid:     events.BookingReminderPayload{},
		wantMissing: bookingReminderMissingFields,
		wantKey:     "processed:email_booking_reminder_admin:booking-1:user-1:24:2031-05-01 10:00 (Europe/Warsaw)",
		wantData: map[string]string{
			"name": "Anna Nowak", "client_name": "Bob", "start": "2031-05-01 10:00 (Europe/Warsaw)", "duration": "01:00", "hours": "24",
		},
		wantTo: "bob@example.com",
	})
}
