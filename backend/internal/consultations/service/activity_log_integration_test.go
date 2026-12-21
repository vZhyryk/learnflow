//go:build integration

package consultationsservice

import (
	"context"
	"testing"

	activitydomain "learnflow_backend/internal/activity/domain"

	. "github.com/smartystreets/goconvey/convey"
)

// activityEvents returns the event types recorded for the booking, oldest first.
func (f *bookedFixture) activityEvents() []string {
	rows, err := f.pool.Query(context.Background(),
		`SELECT event_type FROM activity_log WHERE resource_type = 'booking' AND resource_id = $1 ORDER BY created_at, event_type`, f.bookingID)
	So(err, ShouldBeNil)
	defer rows.Close()

	events := []string{}
	for rows.Next() {
		var event string
		So(rows.Scan(&event), ShouldBeNil)
		events = append(events, event)
	}
	So(rows.Err(), ShouldBeNil)

	return events
}

func (f *bookedFixture) activityOwners() []string {
	rows, err := f.pool.Query(context.Background(), `SELECT user_id FROM activity_log WHERE resource_id = $1`, f.bookingID)
	So(err, ShouldBeNil)
	defer rows.Close()

	owners := []string{}
	for rows.Next() {
		var owner string
		So(rows.Scan(&owner), ShouldBeNil)
		owners = append(owners, owner)
	}

	return owners
}

func TestBookingActivity_Integration(t *testing.T) {
	Convey("Given a committed booking", t, func() {
		f := newBookedFixture(t)
		ctx := context.Background()

		Convey("Creating it recorded one create event, owned by the client", func() {
			So(f.activityEvents(), ShouldResemble, []string{string(activitydomain.EventTypeCreate)})
			So(f.activityOwners(), ShouldResemble, []string{f.owner})
		})

		Convey("A client cancel adds a cancel event", func() {
			So(f.svc.CancelBookingByUser(ctx, f.bookingID, f.owner), ShouldBeNil)

			So(f.activityEvents(), ShouldResemble, []string{string(activitydomain.EventTypeCreate), string(activitydomain.EventTypeCancel)})
		})

		Convey("A consultant cancel adds nothing to the client's history", func() {
			So(f.svc.CancelBookingByAdmin(ctx, f.bookingID, f.adminID), ShouldBeNil)

			So(f.activityEvents(), ShouldResemble, []string{string(activitydomain.EventTypeCreate)})
		})
	})
}
