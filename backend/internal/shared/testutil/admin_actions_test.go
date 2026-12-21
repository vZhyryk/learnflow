package testutil

import (
	"context"
	"testing"

	auditdomain "learnflow_backend/internal/audit/domain"

	. "github.com/smartystreets/goconvey/convey"
)

func TestAdminActionMocks(t *testing.T) {
	Convey("Given the shared admin-action mocks", t, func() {
		action := &auditdomain.AdminAction{ID: "a-1"}

		Convey("NoopAdminActions accepts any action", func() {
			So(NoopAdminActions().CreateAdminAction(context.Background(), action), ShouldBeNil)
		})

		Convey("CapturingAdminActions records the actions in order and returns the configured error", func() {
			var got []*auditdomain.AdminAction
			mock := CapturingAdminActions(&got, ErrDBUnexpected)

			So(mock.CreateAdminAction(context.Background(), action), ShouldEqual, ErrDBUnexpected)
			So(mock.CreateAdminAction(context.Background(), &auditdomain.AdminAction{ID: "a-2"}), ShouldEqual, ErrDBUnexpected)
			So(got, ShouldHaveLength, 2)
			So(got[0], ShouldEqual, action)
			So(got[1].ID, ShouldEqual, "a-2")
		})

		Convey("An unset mock panics with a descriptive message", func() {
			unset := &MockAdminActionRepo{}

			So(func() {
				err := unset.CreateAdminAction(context.Background(), action)
				So(err, ShouldBeNil)
			}, ShouldPanicWith, "MockAdminActionRepo.CreateAdminAction not set")
		})
	})
}
