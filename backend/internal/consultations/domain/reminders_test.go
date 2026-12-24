package consultationsdomain

import (
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"
)

func TestPlanReminders(t *testing.T) {
	now := time.Date(2031, 5, 1, 8, 0, 0, 0, time.UTC)

	cases := []struct {
		name  string
		lead  time.Duration
		hours []int
	}{
		{"more than 48 hours ahead gets both", 48*time.Hour + time.Minute, []int{24, 3}},
		{"exactly 48 hours ahead gets only the 3 hour one", 48 * time.Hour, []int{3}},
		{"more than 12 hours ahead gets only the 3 hour one", 12*time.Hour + time.Minute, []int{3}},
		{"exactly 12 hours ahead gets none", 12 * time.Hour, nil},
		{"booked shortly before the start gets none", 3 * time.Hour, nil},
	}

	Convey("Given a booking made at a fixed moment", t, func() {
		for _, tc := range cases {
			Convey(tc.name, func() {
				plans := PlanReminders(now, now.Add(tc.lead))

				var hours []int
				for _, plan := range plans {
					hours = append(hours, plan.HoursBefore)
				}
				So(hours, ShouldResemble, tc.hours)
			})
		}

		Convey("The reminders are sent from 24 and 3 hours before the start and dropped 12 hours and 1 hour before it", func() {
			startsAt := now.Add(72 * time.Hour)

			plans := PlanReminders(now, startsAt)

			So(plans, ShouldResemble, []ReminderPlan{
				{HoursBefore: 24, RemindAt: startsAt.Add(-24 * time.Hour), SendUntil: startsAt.Add(-12 * time.Hour)},
				{HoursBefore: 3, RemindAt: startsAt.Add(-3 * time.Hour), SendUntil: startsAt.Add(-time.Hour)},
			})
		})
	})
}
