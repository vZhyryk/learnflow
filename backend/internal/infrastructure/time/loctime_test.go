package loctime

import (
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"
)

func TestFormatDurationMinutes(t *testing.T) {
	Convey("FormatDurationMinutes", t, func() {
		Convey("renders hours and minutes with leading zeros", func() {
			for minutes, want := range map[int]string{0: "00:00", 5: "00:05", 60: "01:00", 90: "01:30", 605: "10:05"} {
				got, err := FormatDurationMinutes(minutes)

				So(err, ShouldBeNil)
				So(got, ShouldEqual, want)
			}
		})

		Convey("rejects a negative duration", func() {
			_, err := FormatDurationMinutes(-1)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "loctime.FormatDurationMinutes")
		})
	})
}

func TestFormatForEmail(t *testing.T) {
	Convey("FormatForEmail", t, func() {
		warsaw, err := time.LoadLocation("Europe/Warsaw")
		So(err, ShouldBeNil)
		utc := time.Date(2031, 5, 1, 7, 0, 0, 0, time.UTC)

		Convey("converts to the given zone and names it", func() {
			So(FormatForEmail(utc, warsaw), ShouldEqual, "2031-05-01 09:00 (Europe/Warsaw)")
		})

		Convey("keeps the time's own zone when loc is nil", func() {
			So(FormatForEmail(utc, nil), ShouldEqual, "2031-05-01 07:00 (UTC)")
		})
	})
}
