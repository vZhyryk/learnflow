package ptr_test

import (
	"testing"

	"learnflow_backend/internal/shared/ptr"

	. "github.com/smartystreets/goconvey/convey"
)

func TestStringOrNil(t *testing.T) {
	Convey("StringOrNil", t, func() {
		Convey("empty string returns nil", func() {
			So(ptr.StringOrNil(""), ShouldBeNil)
		})
		Convey("non-empty string returns a pointer to it", func() {
			got := ptr.StringOrNil("Alice")
			So(got, ShouldNotBeNil)
			So(*got, ShouldEqual, "Alice")
		})
	})
}
