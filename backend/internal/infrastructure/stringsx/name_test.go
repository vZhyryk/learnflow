package stringsx_test

import (
	"testing"

	"learnflow_backend/internal/infrastructure/stringsx"

	. "github.com/smartystreets/goconvey/convey"
)

func TestFullName(t *testing.T) {
	Convey("FullName", t, func() {
		Convey("joins both parts with one space", func() {
			So(stringsx.FullName("Anna", "Nowak"), ShouldEqual, "Anna Nowak")
		})

		Convey("drops a blank part without leaving a stray space", func() {
			So(stringsx.FullName("Anna", ""), ShouldEqual, "Anna")
			So(stringsx.FullName("", "Nowak"), ShouldEqual, "Nowak")
			So(stringsx.FullName("  Anna ", "  "), ShouldEqual, "Anna")
		})

		Convey("is empty when both parts are blank, so a required-field check can catch it", func() {
			So(stringsx.FullName("", ""), ShouldBeEmpty)
			So(stringsx.FullName(" ", "\t"), ShouldBeEmpty)
		})
	})
}
