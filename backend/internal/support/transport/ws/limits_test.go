package supportws

import (
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"
)

func TestLimits(t *testing.T) {
	Convey("Given the per-user limits", t, func() {
		l := newLimits()
		now := time.Unix(1000, 0)
		l.now = func() time.Time { return now }

		Convey("Connections are capped and freed on disconnect", func() {
			for range maxConnections {
				So(l.connect("u"), ShouldBeTrue)
			}
			So(l.connect("u"), ShouldBeFalse)
			So(l.connect("other"), ShouldBeTrue)
			l.disconnect("u")
			So(l.connect("u"), ShouldBeTrue)
		})

		Convey("Messages are capped per window while other commands go on", func() {
			for range maxMessages {
				So(l.allow("u", true), ShouldBeTrue)
			}
			So(l.allow("u", true), ShouldBeFalse)
			So(l.allow("u", false), ShouldBeTrue)

			now = now.Add(limitWindow)
			So(l.allow("u", true), ShouldBeTrue)
		})

		Convey("All commands together are capped", func() {
			for range maxCommands {
				So(l.allow("u", false), ShouldBeTrue)
			}
			So(l.allow("u", false), ShouldBeFalse)
		})
	})
}

func TestLimitsReconnect(t *testing.T) {
	Convey("Given the per-user limits", t, func() {
		l := newLimits()
		now := time.Unix(1000, 0)
		l.now = func() time.Time { return now }

		Convey("Reconnecting keeps the counters until they expire", func() {
			So(l.connect("u"), ShouldBeTrue)
			So(l.allow("u", true), ShouldBeTrue)
			l.disconnect("u")
			So(l.connect("u"), ShouldBeTrue)
			for range maxMessages - 1 {
				So(l.allow("u", true), ShouldBeTrue)
			}
			So(l.allow("u", true), ShouldBeFalse)
			l.disconnect("u")
			So(l.users, ShouldContainKey, "u")

			now = now.Add(limitWindow)
			So(l.connect("x"), ShouldBeTrue)
			l.disconnect("x")
			So(l.users, ShouldBeEmpty)
		})
	})
}
