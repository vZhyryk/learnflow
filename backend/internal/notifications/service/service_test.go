package notificationsservice

import (
	"context"
	"testing"

	notificationsdomain "learnflow_backend/internal/notifications/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

func TestGetInbox(t *testing.T) {
	Convey("Given a notifications service", t, func() {
		var gotUserID, gotUnreadUserID string
		var gotParams pagination.Params
		var gotUnreadOnly bool
		var listErr, unreadErr error
		unreadCalls := 0
		list := []*notificationsdomain.Notification{{ID: "n-1"}, {ID: "n-2"}}
		svc := newTestService(&mockRepo{
			getUserNotifications: func(_ context.Context, userID string, params pagination.Params, unreadOnly bool) ([]*notificationsdomain.Notification, int, error) {
				gotUserID, gotParams, gotUnreadOnly = userID, params, unreadOnly
				if listErr != nil {
					return nil, 0, listErr
				}
				return list, 7, nil
			},
			countUnread: func(_ context.Context, userID string) (int, error) {
				unreadCalls++
				gotUnreadUserID = userID
				return 3, unreadErr
			},
		})

		Convey("When both reads succeed, the page, total and unread count are combined for that user", func() {
			params := pagination.NewParams(2, 5)

			got, err := svc.GetInbox(context.Background(), "user-1", params, false)

			So(err, ShouldBeNil)
			So(got, ShouldResemble, &notificationsdomain.Inbox{Notifications: list, Total: 7, UnreadCount: 3})
			So(gotUserID, ShouldEqual, "user-1")
			So(gotUnreadUserID, ShouldEqual, "user-1")
			So(gotParams, ShouldResemble, params)
			So(gotUnreadOnly, ShouldBeFalse)
		})

		Convey("When only unread notifications are requested, the flag reaches the repository and the total is the unread count", func() {
			got, err := svc.GetInbox(context.Background(), "user-1", pagination.NewParams(1, 20), true)

			So(err, ShouldBeNil)
			So(gotUnreadOnly, ShouldBeTrue)
			So(got.UnreadCount, ShouldEqual, got.Total)
			So(unreadCalls, ShouldEqual, 0)
		})

		Convey("When listing fails, the error is wrapped with the method name and keeps its cause", func() {
			listErr = testutil.ErrDBUnexpected

			got, err := svc.GetInbox(context.Background(), "user-1", pagination.NewParams(1, 20), false)

			So(got, ShouldBeNil)
			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.GetInbox")
		})

		Convey("When counting unread fails, the error is wrapped with the method name and keeps its cause", func() {
			unreadErr = testutil.ErrDBUnexpected

			got, err := svc.GetInbox(context.Background(), "user-1", pagination.NewParams(1, 20), false)

			So(got, ShouldBeNil)
			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.GetInbox")
		})
	})
}

func TestMarkRead(t *testing.T) {
	Convey("Given a notifications service", t, func() {
		var gotID, gotUserID string
		var repoErr error
		svc := newTestService(&mockRepo{markRead: func(_ context.Context, id, userID string) error {
			gotID, gotUserID = id, userID
			return repoErr
		}})

		Convey("When it succeeds, the id and the owner reach the repository", func() {
			So(svc.MarkRead(context.Background(), "n-1", "user-1"), ShouldBeNil)

			So(gotID, ShouldEqual, "n-1")
			So(gotUserID, ShouldEqual, "user-1")
		})

		Convey("When the notification is not found, the sentinel survives the wrapping", func() {
			repoErr = notificationsdomain.ErrNotificationNotFound

			err := svc.MarkRead(context.Background(), "n-1", "user-1")

			So(err, ShouldWrap, notificationsdomain.ErrNotificationNotFound)
			So(err.Error(), ShouldContainSubstring, "service.MarkRead")
		})
	})
}

func TestMarkAllRead(t *testing.T) {
	Convey("Given a notifications service", t, func() {
		var gotUserID string
		var repoErr error
		svc := newTestService(&mockRepo{markAllRead: func(_ context.Context, userID string) (int64, error) {
			gotUserID = userID
			return 4, repoErr
		}})

		Convey("When it succeeds, the number of marked rows is returned", func() {
			got, err := svc.MarkAllRead(context.Background(), "user-1")

			So(err, ShouldBeNil)
			So(got, ShouldEqual, 4)
			So(gotUserID, ShouldEqual, "user-1")
		})

		Convey("When the repository fails, the error is wrapped with the method name and keeps its cause", func() {
			repoErr = testutil.ErrDBUnexpected

			got, err := svc.MarkAllRead(context.Background(), "user-1")

			So(got, ShouldEqual, 0)
			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.MarkAllRead")
		})
	})
}
