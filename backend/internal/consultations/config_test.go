package consultations_test

import (
	"os"
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"

	"learnflow_backend/internal/consultations"
)

var slotEnvKeys = []string{
	"SLOT_TIME_ZONE",
	"SLOT_WORKING_DAYS",
	"SLOT_DAY_START",
	"SLOT_DAY_END",
	"SLOT_DURATION_MINUTES",
	"SLOT_HORIZON_DAYS",
}

func clearSlotEnv(t *testing.T) {
	t.Helper()

	for _, key := range slotEnvKeys {
		t.Setenv(key, "")

		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
	}
}

func TestLoadSlotScheduleDefaults(t *testing.T) {
	clearSlotEnv(t)

	Convey("Given no SLOT_* variables", t, func() {
		Convey("When the schedule is loaded, the defaults apply", func() {
			schedule, err := consultations.LoadSlotSchedule()

			So(err, ShouldBeNil)
			So(schedule.Location.String(), ShouldEqual, "Europe/Warsaw")
			So(schedule.Weekdays, ShouldHaveLength, 6)
			So(schedule.DayStartMinutes, ShouldEqual, 9*60)
			So(schedule.DayEndMinutes, ShouldEqual, 19*60)
			So(schedule.DurationMinutes, ShouldEqual, 120)
			So(schedule.HorizonDays, ShouldEqual, 60)
		})
	})
}

func TestLoadSlotScheduleCustom(t *testing.T) {
	clearSlotEnv(t)
	t.Setenv("SLOT_TIME_ZONE", "UTC")
	t.Setenv("SLOT_WORKING_DAYS", "mon, WED")
	t.Setenv("SLOT_DAY_START", "10:00")
	t.Setenv("SLOT_DAY_END", "14:00")
	t.Setenv("SLOT_DURATION_MINUTES", "60")
	t.Setenv("SLOT_HORIZON_DAYS", "30")

	Convey("Given custom SLOT_* variables", t, func() {
		Convey("When the schedule is loaded", func() {
			schedule, err := consultations.LoadSlotSchedule()

			So(err, ShouldBeNil)
			So(schedule.Location.String(), ShouldEqual, "UTC")
			So(schedule.Weekdays, ShouldResemble, []time.Weekday{time.Monday, time.Wednesday})
			So(schedule.DayStartMinutes, ShouldEqual, 600)
			So(schedule.DayEndMinutes, ShouldEqual, 840)
			So(schedule.DurationMinutes, ShouldEqual, 60)
			So(schedule.HorizonDays, ShouldEqual, 30)
		})
	})
}

func TestLoadSlotScheduleInvalid(t *testing.T) {
	cases := []struct{ key, value string }{
		{"SLOT_TIME_ZONE", "Mars/Olympus"},
		{"SLOT_WORKING_DAYS", "Mon,Funday"},
		{"SLOT_DAY_START", "9am"},
		{"SLOT_DAY_END", "25:00"},
		{"SLOT_DURATION_MINUTES", "700"},
		{"SLOT_HORIZON_DAYS", "9999"},
	}

	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			clearSlotEnv(t)
			t.Setenv(tc.key, tc.value)

			Convey("Given "+tc.key+" is "+tc.value, t, func() {
				_, err := consultations.LoadSlotSchedule()

				So(err, ShouldNotBeNil)
				So(err.Error(), ShouldContainSubstring, "consultations.LoadSlotSchedule")
			})
		})
	}
}
