package consultationservice

import (
	"context"
	"strings"
	"testing"

	auditdomain "learnflow_backend/internal/audit/domain"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

const (
	briefID = "44444444-4444-4444-8444-444444444444"
	userID  = "55555555-5555-4555-8555-555555555555"
)

func padded(text string) string {
	return "  " + text + "  "
}

func TestUpdateContextBrief(t *testing.T) {
	Convey("Given an update request", t, func() {
		req := consultationsdomain.UpdateBriefContextRequest{
			BriefID:  briefID,
			UserID:   userID,
			GoalType: consultationsdomain.CheckPartnerBriefGoal,
			Goal:     padded("check my partner honestly"),
			Context:  padded(strings.Repeat("x", 500)),
		}
		brief := &consultationsdomain.Brief{ID: briefID, UserID: userID}
		booking := &consultationsdomain.Booking{BriefID: briefID, Status: consultationsdomain.CreatedBookingStatus}
		var got consultationsdomain.Brief
		var briefErr, bookingErr, updateErr error
		build := func() *Service {
			return newTestBookingService(nil, &mockBriefRepo{
				getBriefByID: func(context.Context, string) (*consultationsdomain.Brief, error) { return brief, briefErr },
				updateContextBrief: func(_ context.Context, b consultationsdomain.Brief) error {
					got = b
					return updateErr
				},
			}, &mockBookingRepo{
				getBookingByBriefID: func(context.Context, string) (*consultationsdomain.Booking, error) { return booking, bookingErr },
			}, nil)
		}

		Convey("When the booking is still created, the repository updates it", func() {
			err := build().UpdateContextBrief(context.Background(), req)

			So(err, ShouldBeNil)
			So(got.ID, ShouldEqual, briefID)
			So(got.UserID, ShouldEqual, userID)
			So(got.GoalType, ShouldEqual, consultationsdomain.CheckPartnerBriefGoal)
			So(got.Goal, ShouldEqual, "check my partner honestly")
			So(got.Context, ShouldEqual, strings.Repeat("x", 500))
		})

		Convey("When the brief is not found", func() {
			briefErr = consultationsdomain.ErrBriefNotFound
			err := build().UpdateContextBrief(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrBriefNotFound)
			So(err.Error(), ShouldContainSubstring, "service.UpdateContextBrief")
		})

		Convey("When the brief belongs to another user, it looks not found", func() {
			brief.UserID = "66666666-6666-4666-8666-666666666666"
			err := build().UpdateContextBrief(context.Background(), req)

			So(err, ShouldEqual, consultationsdomain.ErrBriefNotFound)
			So(got.ID, ShouldBeEmpty)
		})

		Convey("When loading the booking fails", func() {
			bookingErr = testutil.ErrDBUnexpected
			err := build().UpdateContextBrief(context.Background(), req)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.UpdateContextBrief")
			So(got.ID, ShouldBeEmpty)
		})

		Convey("When the booking is no longer in created status, nothing is updated", func() {
			booking.Status = consultationsdomain.ConfirmedBookingStatus
			err := build().UpdateContextBrief(context.Background(), req)

			So(err, ShouldEqual, consultationsdomain.ErrCanceledBooking)
			So(got.ID, ShouldBeEmpty)
		})

		Convey("When the repository update fails", func() {
			updateErr = consultationsdomain.ErrBriefNotFound
			err := build().UpdateContextBrief(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrBriefNotFound)
			So(err.Error(), ShouldContainSubstring, "service.UpdateContextBrief")
		})
	})
}

func TestAddNotesToBrief(t *testing.T) {
	Convey("Given a notes request", t, func() {
		req := consultationsdomain.AddBriefNotesRequest{BriefID: briefID, AdminUserID: admin, ReviewNotes: padded("ask about the history")}

		Convey("When the notes are saved", func() {
			var gotNotes, gotID string
			var gotAction *auditdomain.AdminAction
			svc := newTestServiceWithBriefs(nil, &mockBriefRepo{
				addNotesToBrief: func(_ context.Context, notes, id string) error {
					gotNotes, gotID = notes, id
					return nil
				},
			}, &mockActionRepo{createAdminAction: func(_ context.Context, action *auditdomain.AdminAction) error {
				gotAction = action
				return nil
			}})

			So(svc.AddNotesToBrief(context.Background(), req), ShouldBeNil)
			So(gotNotes, ShouldEqual, "ask about the history")
			So(gotID, ShouldEqual, briefID)
			So(gotAction.AdminUserID, ShouldEqual, admin)
			So(gotAction.ActionType, ShouldEqual, auditdomain.ActionAddNotes)
			So(gotAction.TargetType, ShouldEqual, auditdomain.TargetBrief)
			So(gotAction.TargetID, ShouldEqual, briefID)
		})

		Convey("When the brief is not found, nothing is audited", func() {
			svc := newTestServiceWithBriefs(nil, &mockBriefRepo{
				addNotesToBrief: func(context.Context, string, string) error { return consultationsdomain.ErrBriefNotFound },
			}, &mockActionRepo{})

			err := svc.AddNotesToBrief(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrBriefNotFound)
			So(err.Error(), ShouldContainSubstring, "service.AddNotesToBrief")
		})

		Convey("When the audit write fails", func() {
			svc := newTestServiceWithBriefs(nil, &mockBriefRepo{
				addNotesToBrief: func(context.Context, string, string) error { return nil },
			}, &mockActionRepo{createAdminAction: func(context.Context, *auditdomain.AdminAction) error {
				return testutil.ErrDBUnexpected
			}})

			So(svc.AddNotesToBrief(context.Background(), req), ShouldNotBeNil)
		})
	})
}
