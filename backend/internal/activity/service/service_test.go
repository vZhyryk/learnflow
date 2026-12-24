package activityservice

import (
	"context"
	"errors"
	"testing"

	activitydomain "learnflow_backend/internal/activity/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

func TestGetUserHistory(t *testing.T) {
	Convey("Given an activity service", t, func() {
		var gotUserID string
		var gotParams pagination.Params
		var repoErr error
		entries := []*activitydomain.ActivityLog{{ID: "a-1"}, {ID: "a-2"}}
		svc := newTestService(&mockActivityRepo{
			getUserActivity: func(_ context.Context, userID string, params pagination.Params) ([]*activitydomain.ActivityLog, int, error) {
				gotUserID, gotParams = userID, params
				if repoErr != nil {
					return nil, 0, repoErr
				}
				return entries, 7, nil
			},
		})

		Convey("When the repository returns entries, they and the total are passed through with the user and page", func() {
			params := pagination.NewParams(2, 5)

			got, total, err := svc.GetUserHistory(context.Background(), "user-1", params)

			So(err, ShouldBeNil)
			So(got, ShouldResemble, entries)
			So(total, ShouldEqual, 7)
			So(gotUserID, ShouldEqual, "user-1")
			So(gotParams, ShouldResemble, params)
		})

		Convey("When the repository fails, the error is wrapped with the method name and keeps its cause", func() {
			repoErr = testutil.ErrDBUnexpected

			got, total, err := svc.GetUserHistory(context.Background(), "user-1", pagination.NewParams(1, 20))

			So(got, ShouldBeNil)
			So(total, ShouldEqual, 0)
			So(err.Error(), ShouldContainSubstring, "service.GetUserHistory")
			So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)
		})
	})
}
