package testutil

import (
	"errors"
	"testing"

	auditdomain "learnflow_backend/internal/audit/domain"

	//nolint:staticcheck // project convention — dot-import Convey, same as every *_test.go file
	. "github.com/smartystreets/goconvey/convey"
)

// AdminActionCase is one mutating service operation and the audit entry it must write.
type AdminActionCase struct {
	Name string
	Run  func(actions *MockAdminActionRepo) error
	Want auditdomain.AdminAction
}

// TestAdminActionsWritten checks that every case writes exactly its audit entry.
func TestAdminActionsWritten(t *testing.T, subject string, cases []AdminActionCase) {
	t.Helper()

	Convey("Given each mutating "+subject+" operation", t, func() {
		for _, tc := range cases {
			Convey(tc.Name+" writes exactly one audit entry attributed to the admin", func() {
				var got []*auditdomain.AdminAction
				So(tc.Run(CapturingAdminActions(&got, nil)), ShouldBeNil)
				So(got, ShouldResemble, []*auditdomain.AdminAction{&tc.Want})
			})
		}
	})
}

// TestAdminActionsFailureReturned checks that every case returns the error of a failing audit write.
func TestAdminActionsFailureReturned(t *testing.T, subject string, cases []AdminActionCase) {
	t.Helper()

	Convey("Given each mutating "+subject+" operation", t, func() {
		for _, tc := range cases {
			Convey(tc.Name+" returns the audit error", func() {
				var got []*auditdomain.AdminAction
				err := tc.Run(CapturingAdminActions(&got, ErrDBUnexpected))
				So(errors.Is(err, ErrDBUnexpected), ShouldBeTrue)
			})
		}
	})
}
