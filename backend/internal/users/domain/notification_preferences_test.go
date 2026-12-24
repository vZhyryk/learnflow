package usersdomain

import (
	"errors"
	"learnflow_backend/internal/shared/testutil"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
)

func TestDefaultNotificationPreferences(t *testing.T) {
	Convey("DefaultNotificationPreferences", t, func() {
		Convey("Every opt-out email is on, like the column defaults", func() {
			So(DefaultNotificationPreferences(), ShouldResemble, &NotificationPreferences{
				EmailOnAnnouncement:   true,
				EmailOnSupportReply:   true,
				EmailOnSupportMessage: true,
			})
		})

		Convey("Each call returns a fresh value, so a caller cannot change the defaults for others", func() {
			first := DefaultNotificationPreferences()
			first.EmailOnAnnouncement = false

			So(DefaultNotificationPreferences().EmailOnAnnouncement, ShouldBeTrue)
		})
	})
}

func TestChangeNotificationPreferencesRequestValidate(t *testing.T) {
	Convey("ChangeNotificationPreferencesRequest.Validate", t, func() {
		Convey("A request that sets no flag is rejected", func() {
			req := ChangeNotificationPreferencesRequest{}

			So(errors.Is(req.Validate(), ErrNoPreferencesProvided), ShouldBeTrue)
		})

		Convey("A request that sets any single flag is valid, true or false", func() {
			cases := []ChangeNotificationPreferencesRequest{
				{EmailOnAnnouncement: testutil.Ptr(false)},
				{EmailOnSupportReply: testutil.Ptr(true)},
				{EmailOnSupportMessage: testutil.Ptr(false)},
			}
			for _, req := range cases {
				So(req.Validate(), ShouldBeNil)
			}
		})

		Convey("A request that sets all flags is valid", func() {
			req := ChangeNotificationPreferencesRequest{EmailOnAnnouncement: testutil.Ptr(true), EmailOnSupportReply: testutil.Ptr(false), EmailOnSupportMessage: testutil.Ptr(true)}

			So(req.Validate(), ShouldBeNil)
		})
	})
}
