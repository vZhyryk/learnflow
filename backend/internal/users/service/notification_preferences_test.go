package usersservice

import (
	"context"
	"testing"

	"learnflow_backend/internal/shared/testutil"
	usersdomain "learnflow_backend/internal/users/domain"

	. "github.com/smartystreets/goconvey/convey"
)

func TestGetNotificationPreferences(t *testing.T) {
	Convey("Given a users service", t, func() {
		var gotUserID string
		var repoErr error
		stored := &usersdomain.NotificationPreferences{EmailOnAnnouncement: false, EmailOnSupportReply: true, EmailOnSupportMessage: true}
		svc := newTestPrefsService(&mockPrefsRepo{
			getNotificationPreferences: func(_ context.Context, userID string) (*usersdomain.NotificationPreferences, error) {
				gotUserID = userID
				return stored, repoErr
			},
		})

		Convey("When the repository returns the flags, they are passed through for that user", func() {
			got, err := svc.GetNotificationPreferences(context.Background(), "user-1")

			So(err, ShouldBeNil)
			So(got, ShouldResemble, stored)
			So(gotUserID, ShouldEqual, "user-1")
		})

		Convey("When the repository fails, the error is wrapped with the method name and keeps its cause", func() {
			repoErr = testutil.ErrDBUnexpected

			got, err := svc.GetNotificationPreferences(context.Background(), "user-1")

			So(got, ShouldBeNil)
			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.GetNotificationPreferences")
		})
	})
}

func TestChangeNotificationPreferences(t *testing.T) {
	Convey("Given a users service", t, func() {
		var gotReq usersdomain.ChangeNotificationPreferencesRequest
		var repoErr error
		result := &usersdomain.NotificationPreferences{EmailOnAnnouncement: false, EmailOnSupportReply: true, EmailOnSupportMessage: true}
		svc := newTestPrefsService(&mockPrefsRepo{
			upsertNotificationPreferences: func(_ context.Context, req usersdomain.ChangeNotificationPreferencesRequest) (*usersdomain.NotificationPreferences, error) {
				gotReq = req
				return result, repoErr
			},
		})
		userID := "user-1"
		req := usersdomain.ChangeNotificationPreferencesRequest{UserID: &userID, EmailOnAnnouncement: testutil.Ptr(false)}

		Convey("When the update succeeds, the full result is returned and the request reaches the repository unchanged", func() {
			got, err := svc.ChangeNotificationPreferences(context.Background(), req)

			So(err, ShouldBeNil)
			So(got, ShouldResemble, result)
			So(gotReq, ShouldResemble, req)
		})

		Convey("When the repository fails, the error is wrapped with the method name and keeps its cause", func() {
			repoErr = testutil.ErrDBUnexpected

			got, err := svc.ChangeNotificationPreferences(context.Background(), req)

			So(got, ShouldBeNil)
			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.ChangeNotificationPreferences")
		})
	})
}
