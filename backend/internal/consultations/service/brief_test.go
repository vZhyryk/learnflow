package consultationsservice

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

		Convey("When the booking is cancelled, nothing is updated", func() {
			booking.Status = consultationsdomain.CancelledBookingStatus
			err := build().UpdateContextBrief(context.Background(), req)

			So(err, ShouldEqual, consultationsdomain.ErrCanceledBooking)
			So(got.ID, ShouldBeEmpty)
		})
	})
}

func TestUpdateContextBriefNotEditable(t *testing.T) {
	Convey("Given a brief whose booking is past the created status", t, func() {
		req := consultationsdomain.UpdateBriefContextRequest{
			BriefID:  briefID,
			UserID:   userID,
			GoalType: consultationsdomain.CheckPartnerBriefGoal,
			Goal:     padded("check my partner honestly"),
			Context:  padded(strings.Repeat("x", 500)),
		}
		booking := &consultationsdomain.Booking{BriefID: briefID}
		updated := false
		svc := newTestBookingService(nil, &mockBriefRepo{
			getBriefByID: func(context.Context, string) (*consultationsdomain.Brief, error) {
				return &consultationsdomain.Brief{ID: briefID, UserID: userID}, nil
			},
			updateContextBrief: func(context.Context, consultationsdomain.Brief) error {
				updated = true
				return nil
			},
		}, &mockBookingRepo{
			getBookingByBriefID: func(context.Context, string) (*consultationsdomain.Booking, error) { return booking, nil },
		}, nil)

		for _, status := range []consultationsdomain.BookingStatus{
			consultationsdomain.ConfirmedBookingStatus,
			consultationsdomain.CompletedBookingStatus,
			consultationsdomain.NoShowBookingStatus,
		} {
			Convey("When the booking is "+string(status)+", it can no longer be edited", func() {
				booking.Status = status

				err := svc.UpdateContextBrief(context.Background(), req)

				So(err, ShouldEqual, consultationsdomain.ErrBookingNotEditable)
				So(updated, ShouldBeFalse)
			})
		}
	})
}

func TestAddNotesToBrief(t *testing.T) {
	Convey("Given a notes request", t, func() {
		req := consultationsdomain.AddBriefNotesRequest{BriefID: briefID, AdminUserID: admin, ReviewNotes: padded("ask about the history")}

		Convey("When the notes are saved", func() {
			var gotNotes, gotID, gotAdmin string
			var gotAction *auditdomain.AdminAction
			svc := newTestServiceWithBriefs(nil, &mockBriefRepo{
				addNotesToBrief: func(_ context.Context, notes, id, adminID string) error {
					gotNotes, gotID, gotAdmin = notes, id, adminID
					return nil
				},
			}, &mockActionRepo{createAdminAction: func(_ context.Context, action *auditdomain.AdminAction) error {
				gotAction = action
				return nil
			}})

			So(svc.AddNotesToBrief(context.Background(), req), ShouldBeNil)
			So(gotNotes, ShouldEqual, "ask about the history")
			So(gotID, ShouldEqual, briefID)
			So(gotAdmin, ShouldEqual, admin)
			So(gotAction.AdminUserID, ShouldEqual, admin)
			So(gotAction.ActionType, ShouldEqual, auditdomain.ActionAddNotes)
			So(gotAction.TargetType, ShouldEqual, auditdomain.TargetBrief)
			So(gotAction.TargetID, ShouldEqual, briefID)
		})

		Convey("When the brief is not found, nothing is audited", func() {
			svc := newTestServiceWithBriefs(nil, &mockBriefRepo{
				addNotesToBrief: func(context.Context, string, string, string) error { return consultationsdomain.ErrBriefNotFound },
			}, &mockActionRepo{})

			err := svc.AddNotesToBrief(context.Background(), req)

			So(err, ShouldWrap, consultationsdomain.ErrBriefNotFound)
			So(err.Error(), ShouldContainSubstring, "service.AddNotesToBrief")
		})

		Convey("When the audit write fails", func() {
			svc := newTestServiceWithBriefs(nil, &mockBriefRepo{
				addNotesToBrief: func(context.Context, string, string, string) error { return nil },
			}, &mockActionRepo{createAdminAction: func(context.Context, *auditdomain.AdminAction) error {
				return testutil.ErrDBUnexpected
			}})

			So(svc.AddNotesToBrief(context.Background(), req), ShouldNotBeNil)
		})
	})
}

func TestUpdateContextBriefFailures(t *testing.T) {
	Convey("Given an update request for the user's own brief", t, func() {
		req := consultationsdomain.UpdateBriefContextRequest{
			BriefID: briefID, UserID: userID, GoalType: consultationsdomain.CheckPartnerBriefGoal,
			Goal: "check my partner honestly", Context: strings.Repeat("x", 500),
		}
		var bookingErr, updateErr error
		updated := false
		build := func() *Service {
			return newTestBookingService(nil, &mockBriefRepo{
				getBriefByID: func(context.Context, string) (*consultationsdomain.Brief, error) {
					return &consultationsdomain.Brief{ID: briefID, UserID: userID}, nil
				},
				updateContextBrief: func(context.Context, consultationsdomain.Brief) error {
					updated = true
					return updateErr
				},
			}, &mockBookingRepo{
				getBookingByBriefID: func(context.Context, string) (*consultationsdomain.Booking, error) {
					return &consultationsdomain.Booking{BriefID: briefID, Status: consultationsdomain.CreatedBookingStatus}, bookingErr
				},
			}, nil)
		}

		Convey("When no booking holds the brief, the brief looks not found", func() {
			bookingErr = consultationsdomain.ErrBookingNotFound

			So(build().UpdateContextBrief(context.Background(), req), ShouldEqual, consultationsdomain.ErrBriefNotFound)
			So(updated, ShouldBeFalse)
		})

		Convey("When the update fails", func() {
			updateErr = testutil.ErrDBUnexpected
			err := build().UpdateContextBrief(context.Background(), req)

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "service.UpdateContextBrief")
		})
	})
}
