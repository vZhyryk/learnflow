//go:build integration

package consultationsservice

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

// outboxPayloads returns the booking's outbox rows keyed by event type, with their JSON payloads decoded.
func (f *bookedFixture) outboxPayloads(t *testing.T) map[events.EventType]map[string]any {
	t.Helper()

	rows, err := f.pool.Query(context.Background(),
		`SELECT event_type, payload_json FROM event_outbox WHERE aggregate_type = 'booking' AND aggregate_id = $1`, f.bookingID)
	So(err, ShouldBeNil)
	defer rows.Close()

	got := map[events.EventType]map[string]any{}
	for rows.Next() {
		var eventType string
		var raw []byte
		So(rows.Scan(&eventType, &raw), ShouldBeNil)

		payload := map[string]any{}
		So(json.Unmarshal(raw, &payload), ShouldBeNil)
		got[events.EventType(eventType)] = payload
	}
	So(rows.Err(), ShouldBeNil)

	return got
}

// withProfile gives a fixture user committed profile names, removed again before the users are deleted.
func (f *bookedFixture) withProfile(t *testing.T, userID, firstName, lastName string) {
	t.Helper()

	_, err := f.pool.Exec(context.Background(),
		`INSERT INTO user_profiles (user_id, first_name, last_name) VALUES ($1, $2, $3)`, userID, firstName, lastName)
	So(err, ShouldBeNil)
	t.Cleanup(func() {
		f.pool.Exec(context.Background(), `DELETE FROM user_profiles WHERE user_id = $1`, userID) //nolint:errcheck,gosec // best-effort cleanup
	})
}

// newConsultant adds a committed user whose slots are removed before the fixture deletes the users.
func (f *bookedFixture) newConsultant(t *testing.T) string {
	t.Helper()

	id := f.newUser(t)
	t.Cleanup(func() {
		f.pool.Exec(context.Background(), `DELETE FROM consultation_slots WHERE consultant_id = $1`, id) //nolint:errcheck,gosec // best-effort cleanup
	})

	return id
}

func (f *bookedFixture) email(t *testing.T, userID string) string {
	t.Helper()

	var email string
	So(f.pool.QueryRow(context.Background(), `SELECT email FROM users WHERE id = $1`, userID).Scan(&email), ShouldBeNil)

	return email
}

func TestRescheduleBookingOutbox_Integration(t *testing.T) {
	Convey("Given a committed booking whose client and consultant have profiles", t, func() {
		f := newBookedFixture(t)
		ctx := context.Background()
		f.withProfile(t, f.owner, "Bob", "Kowalski")
		f.withProfile(t, f.consultantID, "Anna", "Nowak")
		f.clearOutbox()
		newSlot := testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, "2041-05-02", "12:00", "available")
		req := consultationsdomain.RescheduleBookingRequest{BookingID: f.bookingID, UserID: f.owner, SlotID: newSlot}

		Convey("A move within the same consultant writes the consultant and client notifications in the same transaction", func() {
			So(f.svc.RescheduleBooking(ctx, req), ShouldBeNil)

			got := f.outboxPayloads(t)
			So(got, ShouldHaveLength, 2)

			toConsultant := got[events.EventBookingAdminRescheduled]
			So(toConsultant, ShouldNotBeNil)
			So(toConsultant["booking_id"], ShouldEqual, f.bookingID)
			So(toConsultant["email"], ShouldEqual, f.email(t, f.consultantID))
			So(toConsultant["consultant_name"], ShouldEqual, "Anna")
			So(toConsultant["client_name"], ShouldEqual, "Bob Kowalski")

			toClient := got[events.EventBookingUserRescheduled]
			So(toClient, ShouldNotBeNil)
			So(toClient["email"], ShouldEqual, f.email(t, f.owner))
			So(toClient["client_name"], ShouldEqual, "Bob")
			So(toClient["consultant_name"], ShouldEqual, "Anna Nowak")
			So(toClient["old_start"], ShouldEqual, "2041-05-01 10:00 (Europe/Warsaw)")
			So(toClient["new_start"], ShouldEqual, "2041-05-02 12:00 (Europe/Warsaw)")
			So(toClient["duration"], ShouldEqual, "02:00")
		})

		Convey("A move to another consultant also tells the previous consultant", func() {
			other := f.newConsultant(t)
			f.withProfile(t, other, "Ola", "Lis")
			req.SlotID = testutil.InsertTestConsultationSlot(t, f.pool, other, "2041-05-03", "12:00", "available")

			So(f.svc.RescheduleBooking(ctx, req), ShouldBeNil)

			got := f.outboxPayloads(t)
			So(got, ShouldHaveLength, 3)
			So(got[events.EventBookingAdminRescheduled]["email"], ShouldEqual, f.email(t, other))

			toPrevious := got[events.EventBookingChangedRescheduled]
			So(toPrevious, ShouldNotBeNil)
			So(toPrevious["email"], ShouldEqual, f.email(t, f.consultantID))
			So(toPrevious["consultant_name"], ShouldEqual, "Anna")
			So(toPrevious["client_name"], ShouldEqual, "Bob Kowalski")
		})

		Convey("A taken target slot writes no notification", func() {
			req.SlotID = testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, "2041-05-03", "12:00", "booked")

			So(errors.Is(f.svc.RescheduleBooking(ctx, req), consultationsdomain.ErrSlotNotAvailable), ShouldBeTrue)
			So(f.outboxPayloads(t), ShouldBeEmpty)
		})

		Convey("When the previous consultant is blocked, the move goes through and only they get no email", func() {
			other := f.newConsultant(t)
			f.withProfile(t, other, "Ola", "Lis")
			req.SlotID = testutil.InsertTestConsultationSlot(t, f.pool, other, "2041-05-03", "12:00", "available")
			_, err := f.pool.Exec(ctx, `UPDATE users SET status = 'blocked' WHERE id = $1`, f.consultantID)
			So(err, ShouldBeNil)
			t.Cleanup(func() {
				f.pool.Exec(context.Background(), `UPDATE users SET status = 'active' WHERE id = $1`, f.consultantID) //nolint:errcheck,gosec // best-effort cleanup
			})

			So(f.svc.RescheduleBooking(ctx, req), ShouldBeNil)

			So(f.slotStatus(f.slotID), ShouldEqual, "available")
			So(f.slotStatus(req.SlotID), ShouldEqual, "booked")
			got := f.outboxPayloads(t)
			So(got, ShouldHaveLength, 2)
			So(got[events.EventBookingChangedRescheduled], ShouldBeNil)
			So(got[events.EventBookingAdminRescheduled]["email"], ShouldEqual, f.email(t, other))
			So(got[events.EventBookingUserRescheduled]["consultant_name"], ShouldEqual, "Ola Lis")
		})
	})
}
