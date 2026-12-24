package adminservice

import (
	"context"
	"errors"
	"fmt"
	admindomain "learnflow_backend/internal/admin/domain"
	auditdomain "learnflow_backend/internal/audit/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"
)

func TestCreateAnnouncement(t *testing.T) {
	Convey("Given an admin service", t, func() {
		repo := &testutil.MockAnnouncementRepo{}
		srv := newTestService(repo)

		Convey("When the repository returns an error", func() {
			repo.CreateAnnouncementFn = func(_ context.Context, _ *admindomain.Announcement) (*admindomain.Announcement, error) {
				return nil, testutil.ErrDBUnexpected
			}

			id, err := srv.CreateAnnouncement(context.Background(), admindomain.CreateAnnouncementRequest{})
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "db connection lost")
			So(id, ShouldBeEmpty)
		})

		Convey("When it succeeds", func() {
			var got *admindomain.Announcement
			repo.CreateAnnouncementFn = func(_ context.Context, announcement *admindomain.Announcement) (*admindomain.Announcement, error) {
				got = announcement
				return &admindomain.Announcement{ID: "announcement-123"}, nil
			}

			id, err := srv.CreateAnnouncement(context.Background(), admindomain.CreateAnnouncementRequest{Title: "T", CreatedByUserID: "user-1"})
			So(err, ShouldBeNil)
			So(id, ShouldEqual, "announcement-123")
			So(got.CreatedByUserID, ShouldEqual, "user-1")
		})

		Convey("When it succeeds the audit entry is written", func() {
			var actions []*auditdomain.AdminAction
			srv = newTestServiceWithActions(repo, capturingAdminActions(&actions, nil))
			repo.CreateAnnouncementFn = func(_ context.Context, _ *admindomain.Announcement) (*admindomain.Announcement, error) {
				return &admindomain.Announcement{ID: "announcement-123"}, nil
			}

			_, err := srv.CreateAnnouncement(context.Background(), admindomain.CreateAnnouncementRequest{Title: "T", CreatedByUserID: "user-1"})
			So(err, ShouldBeNil)
			So(actions, ShouldResemble, []*auditdomain.AdminAction{{
				AdminUserID: "user-1",
				ActionType:  auditdomain.ActionCreateItem,
				TargetType:  auditdomain.TargetAnnouncement,
				TargetID:    "announcement-123",
			}})
		})

		Convey("When the audit write fails", func() {
			var actions []*auditdomain.AdminAction
			srv = newTestServiceWithActions(repo, capturingAdminActions(&actions, testutil.ErrDBUnexpected))
			repo.CreateAnnouncementFn = func(_ context.Context, _ *admindomain.Announcement) (*admindomain.Announcement, error) {
				return &admindomain.Announcement{ID: "announcement-123"}, nil
			}

			_, err := srv.CreateAnnouncement(context.Background(), admindomain.CreateAnnouncementRequest{Title: "T", CreatedByUserID: "user-1"})
			So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)
		})
	})
}

func getValidAnnouncement(_ context.Context, _ string) (*admindomain.Announcement, error) {
	entityID := "course-123"
	entityType := admindomain.CourseEntityType
	return &admindomain.Announcement{
		ID:         "announcement-123",
		Title:      "old title",
		EntityID:   &entityID,
		EntityType: &entityType,
	}, nil
}

func newUpdateAnnouncementFixture() (*testutil.MockAnnouncementRepo, *Service) {
	repo := &testutil.MockAnnouncementRepo{GetAnnouncementByIDFn: getValidAnnouncement}
	return repo, newTestService(repo)
}

func TestUpdateAnnouncement(t *testing.T) {
	Convey("Given an admin service", t, func() {
		repo, srv := newUpdateAnnouncementFixture()

		Convey("When fetching the existing announcement fails", func() {
			repo.GetAnnouncementByIDFn = func(_ context.Context, _ string) (*admindomain.Announcement, error) {
				return nil, admindomain.ErrAnnouncementNotFound
			}

			err := srv.UpdateAnnouncement(context.Background(), admindomain.UpdateAnnouncementRequest{ID: "announcement-123"})
			So(errors.Is(err, admindomain.ErrAnnouncementNotFound), ShouldBeTrue)
		})

		Convey("When the resulting announcement has entityID set but no entityType", func() {
			repo.GetAnnouncementByIDFn = func(_ context.Context, _ string) (*admindomain.Announcement, error) {
				entityID := "course-123"
				return &admindomain.Announcement{ID: "announcement-123", EntityID: &entityID, EntityType: nil}, nil
			}

			err := srv.UpdateAnnouncement(context.Background(), admindomain.UpdateAnnouncementRequest{ID: "announcement-123"})
			So(errors.Is(err, admindomain.ErrEntityDataMisMatch), ShouldBeTrue)
		})

		Convey("When the announcement is already approved", func() {
			approvedAt := time.Now()
			repo.GetAnnouncementByIDFn = func(_ context.Context, _ string) (*admindomain.Announcement, error) {
				return &admindomain.Announcement{ID: "announcement-123", ApprovedAt: &approvedAt}, nil
			}

			err := srv.UpdateAnnouncement(context.Background(), admindomain.UpdateAnnouncementRequest{ID: "announcement-123"})
			So(errors.Is(err, admindomain.ErrAnnouncementApproved), ShouldBeTrue)
		})

		Convey("When a concurrent approve wins between the read and the update", func() {
			repo.GetAnnouncementByIDFn = func(_ context.Context, _ string) (*admindomain.Announcement, error) {
				return &admindomain.Announcement{ID: "announcement-123"}, nil
			}
			repo.UpdateAnnouncementFn = func(_ context.Context, _ *admindomain.Announcement) error {
				return admindomain.ErrAnnouncementNotFound
			}

			err := srv.UpdateAnnouncement(context.Background(), admindomain.UpdateAnnouncementRequest{ID: "announcement-123"})
			So(errors.Is(err, admindomain.ErrAnnouncementApproved), ShouldBeTrue)
		})
	})
}

func TestUpdateAnnouncementPersistence(t *testing.T) {
	Convey("Given an admin service", t, func() {
		repo, srv := newUpdateAnnouncementFixture()

		Convey("When the repository update fails", func() {
			repo.UpdateAnnouncementFn = func(_ context.Context, _ *admindomain.Announcement) error {
				return testutil.ErrDBUnexpected
			}

			err := srv.UpdateAnnouncement(context.Background(), admindomain.UpdateAnnouncementRequest{ID: "announcement-123"})
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "db connection lost")
		})

		Convey("When it succeeds", func() {
			var applied *admindomain.Announcement
			repo.UpdateAnnouncementFn = func(_ context.Context, a *admindomain.Announcement) error {
				applied = a
				return nil
			}
			newTitle := "new title"

			err := srv.UpdateAnnouncement(context.Background(), admindomain.UpdateAnnouncementRequest{
				ID: "announcement-123", Title: &newTitle,
			})
			So(err, ShouldBeNil)
			So(applied.Title, ShouldEqual, "new title")
		})

		Convey("When it succeeds the audit entry is written", func() {
			var actions []*auditdomain.AdminAction
			srv = newTestServiceWithActions(repo, capturingAdminActions(&actions, nil))
			repo.UpdateAnnouncementFn = func(_ context.Context, _ *admindomain.Announcement) error { return nil }

			err := srv.UpdateAnnouncement(context.Background(), admindomain.UpdateAnnouncementRequest{
				ID: "announcement-123", UpdatedByUserID: "user-2",
			})
			So(err, ShouldBeNil)
			So(actions, ShouldResemble, []*auditdomain.AdminAction{{
				AdminUserID: "user-2",
				ActionType:  auditdomain.ActionUpdateItem,
				TargetType:  auditdomain.TargetAnnouncement,
				TargetID:    "announcement-123",
			}})
		})

		Convey("When the audit write fails", func() {
			var actions []*auditdomain.AdminAction
			srv = newTestServiceWithActions(repo, capturingAdminActions(&actions, testutil.ErrDBUnexpected))
			repo.UpdateAnnouncementFn = func(_ context.Context, _ *admindomain.Announcement) error { return nil }

			err := srv.UpdateAnnouncement(context.Background(), admindomain.UpdateAnnouncementRequest{ID: "announcement-123"})
			So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)
		})
	})
}

const testAnnouncementID = "44444444-4444-4444-4444-444444444444"

func TestApproveAnnouncement(t *testing.T) {
	Convey("Given an admin service", t, func() {
		repo := &testutil.MockAnnouncementRepo{}
		srv := newTestService(repo)

		Convey("When the announcement id is not a UUID", func() {
			err := srv.ApproveAnnouncement(context.Background(), "not-a-uuid", "user-1")
			So(errors.Is(err, admindomain.ErrInvalidID), ShouldBeTrue)
		})

		Convey("When the repository returns an error", func() {
			repo.ApproveAnnouncementFn = testutil.AlwaysFailsDB2
			err := srv.ApproveAnnouncement(context.Background(), testAnnouncementID, "user-1")
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "db connection lost")
		})

		Convey("When it succeeds", func() {
			repo.ApproveAnnouncementFn = testutil.AlwaysNil2
			err := srv.ApproveAnnouncement(context.Background(), testAnnouncementID, "user-1")
			So(err, ShouldBeNil)
		})

		Convey("When it succeeds the approve audit entry is written", func() {
			var actions []*auditdomain.AdminAction
			srv = newTestServiceWithActions(repo, capturingAdminActions(&actions, nil))
			repo.ApproveAnnouncementFn = testutil.AlwaysNil2

			err := srv.ApproveAnnouncement(context.Background(), testAnnouncementID, "user-1")
			So(err, ShouldBeNil)
			So(actions, ShouldResemble, []*auditdomain.AdminAction{{
				AdminUserID: "user-1",
				ActionType:  auditdomain.ActionApproveItem,
				TargetType:  auditdomain.TargetAnnouncement,
				TargetID:    testAnnouncementID,
			}})
		})

		Convey("When it succeeds the fan-out event is written to the outbox", func() {
			var emitted []any
			srv.outbox = testutil.NewCapturingOutbox(&emitted)
			repo.ApproveAnnouncementFn = testutil.AlwaysNil2

			So(srv.ApproveAnnouncement(context.Background(), testAnnouncementID, "user-1"), ShouldBeNil)
			So(fmt.Sprintf("%s", emitted), ShouldContainSubstring, testAnnouncementID)
		})

		Convey("When the outbox write fails the approval fails with the cause", func() {
			srv.outbox = testutil.NewFailingOutbox(testutil.ErrDBUnexpected)
			repo.ApproveAnnouncementFn = testutil.AlwaysNil2

			err := srv.ApproveAnnouncement(context.Background(), testAnnouncementID, "user-1")

			So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)
		})

		Convey("When the audit write fails", func() {
			var actions []*auditdomain.AdminAction
			srv = newTestServiceWithActions(repo, capturingAdminActions(&actions, testutil.ErrDBUnexpected))
			repo.ApproveAnnouncementFn = testutil.AlwaysNil2

			err := srv.ApproveAnnouncement(context.Background(), testAnnouncementID, "user-1")
			So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)
		})
	})
}

func TestSetExpiredNowAnnouncement(t *testing.T) {
	Convey("Given an admin service", t, func() {
		repo := &testutil.MockAnnouncementRepo{}
		var actions []*auditdomain.AdminAction
		srv := newTestServiceWithActions(repo, capturingAdminActions(&actions, nil))

		Convey("When the announcement id is not a UUID nothing is written", func() {
			err := srv.SetExpiredNowAnnouncement(context.Background(), "not-a-uuid", "user-1")

			So(errors.Is(err, admindomain.ErrInvalidID), ShouldBeTrue)
			So(actions, ShouldBeEmpty)
		})

		Convey("When the repository returns an error no audit entry is written", func() {
			repo.SetExpiredNowAnnouncementFn = func(_ context.Context, _ string) error { return testutil.ErrDBUnexpected }

			err := srv.SetExpiredNowAnnouncement(context.Background(), testAnnouncementID, "user-1")

			So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)
			So(err.Error(), ShouldContainSubstring, "service.SetExpiredNowAnnouncement")
			So(actions, ShouldBeEmpty)
		})

		Convey("When the announcement does not exist the sentinel is preserved", func() {
			repo.SetExpiredNowAnnouncementFn = func(_ context.Context, _ string) error { return admindomain.ErrAnnouncementNotFound }

			err := srv.SetExpiredNowAnnouncement(context.Background(), testAnnouncementID, "user-1")

			So(errors.Is(err, admindomain.ErrAnnouncementNotFound), ShouldBeTrue)
		})

		Convey("When it succeeds the id is passed through and the update audit entry is written", func() {
			var gotID string
			repo.SetExpiredNowAnnouncementFn = func(_ context.Context, id string) error {
				gotID = id
				return nil
			}

			err := srv.SetExpiredNowAnnouncement(context.Background(), testAnnouncementID, "user-1")

			So(err, ShouldBeNil)
			So(gotID, ShouldEqual, testAnnouncementID)
			So(actions, ShouldResemble, []*auditdomain.AdminAction{{
				AdminUserID: "user-1",
				ActionType:  auditdomain.ActionUpdateItem,
				TargetType:  auditdomain.TargetAnnouncement,
				TargetID:    testAnnouncementID,
				Details:     map[string]any{"expired_at": true},
			}})
		})

		Convey("When the audit write fails the error is returned", func() {
			srv = newTestServiceWithActions(repo, capturingAdminActions(&actions, testutil.ErrDBUnexpected))
			repo.SetExpiredNowAnnouncementFn = func(_ context.Context, _ string) error { return nil }

			err := srv.SetExpiredNowAnnouncement(context.Background(), testAnnouncementID, "user-1")

			So(errors.Is(err, testutil.ErrDBUnexpected), ShouldBeTrue)
		})
	})
}

func TestGetAnnouncements(t *testing.T) {
	Convey("Given an admin service", t, func() {
		repo := &testutil.MockAnnouncementRepo{}
		srv := newTestService(repo)
		params := pagination.NewParams(1, 20)

		Convey("When the repository returns an error", func() {
			repo.GetAnnouncementsFn = func(_ context.Context, _ pagination.Params) ([]*admindomain.Announcement, int, error) {
				return nil, 0, testutil.ErrDBUnexpected
			}
			_, _, err := srv.GetAnnouncements(context.Background(), params)
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "db connection lost")
		})

		Convey("When it succeeds", func() {
			want := []*admindomain.Announcement{{ID: "announcement-1"}}
			repo.GetAnnouncementsFn = func(_ context.Context, _ pagination.Params) ([]*admindomain.Announcement, int, error) {
				return want, 7, nil
			}
			got, total, err := srv.GetAnnouncements(context.Background(), params)
			So(err, ShouldBeNil)
			So(got, ShouldResemble, want)
			So(total, ShouldEqual, 7)
		})
	})
}

func TestGetUnApprovedAnnouncements(t *testing.T) {
	Convey("Given an admin service", t, func() {
		repo := &testutil.MockAnnouncementRepo{}
		srv := newTestService(repo)
		params := pagination.NewParams(1, 20)

		Convey("When the repository returns an error", func() {
			repo.GetUnApprovedAnnouncementsFn = func(_ context.Context, _ pagination.Params) ([]*admindomain.Announcement, int, error) {
				return nil, 0, testutil.ErrDBUnexpected
			}
			_, _, err := srv.GetUnApprovedAnnouncements(context.Background(), params)
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "db connection lost")
		})

		Convey("When it succeeds", func() {
			want := []*admindomain.Announcement{{ID: "announcement-1"}}
			repo.GetUnApprovedAnnouncementsFn = func(_ context.Context, _ pagination.Params) ([]*admindomain.Announcement, int, error) {
				return want, 7, nil
			}
			got, total, err := srv.GetUnApprovedAnnouncements(context.Background(), params)
			So(err, ShouldBeNil)
			So(got, ShouldResemble, want)
			So(total, ShouldEqual, 7)
		})
	})
}

func TestGetApprovedAnnouncements(t *testing.T) {
	Convey("Given an admin service", t, func() {
		repo := &testutil.MockAnnouncementRepo{}
		srv := newTestService(repo)
		params := pagination.NewParams(1, 20)

		Convey("When the repository returns an error", func() {
			repo.GetApprovedAnnouncementsFn = func(_ context.Context, _ pagination.Params) ([]*admindomain.Announcement, int, error) {
				return nil, 0, testutil.ErrDBUnexpected
			}
			_, _, err := srv.GetApprovedAnnouncements(context.Background(), params)
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "db connection lost")
		})

		Convey("When it succeeds", func() {
			want := []*admindomain.Announcement{{ID: "announcement-1"}}
			repo.GetApprovedAnnouncementsFn = func(_ context.Context, _ pagination.Params) ([]*admindomain.Announcement, int, error) {
				return want, 7, nil
			}
			got, total, err := srv.GetApprovedAnnouncements(context.Background(), params)
			So(err, ShouldBeNil)
			So(got, ShouldResemble, want)
			So(total, ShouldEqual, 7)
		})
	})
}

func TestGetPublicAnnouncements(t *testing.T) {
	Convey("Given an admin service", t, func() {
		repo := &testutil.MockAnnouncementRepo{}
		srv := newTestService(repo)
		params := pagination.NewParams(1, 20)

		Convey("When the repository returns an error", func() {
			repo.GetPublicAnnouncementsFn = func(_ context.Context, _ pagination.Params, _ string) ([]*admindomain.AnnouncementPublic, int, error) {
				return nil, 0, testutil.ErrDBUnexpected
			}
			_, _, err := srv.GetPublicAnnouncements(context.Background(), params, "user-1")
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "service.GetPublicAnnouncements")
			So(err.Error(), ShouldContainSubstring, "db connection lost")
		})

		Convey("When it succeeds, the user ID and params reach the repository", func() {
			var gotUserID string
			var gotParams pagination.Params
			want := []*admindomain.AnnouncementPublic{{ID: "announcement-1"}}
			repo.GetPublicAnnouncementsFn = func(_ context.Context, p pagination.Params, userID string) ([]*admindomain.AnnouncementPublic, int, error) {
				gotParams, gotUserID = p, userID
				return want, 7, nil
			}
			got, total, err := srv.GetPublicAnnouncements(context.Background(), params, "user-1")
			So(err, ShouldBeNil)
			So(got, ShouldResemble, want)
			So(total, ShouldEqual, 7)
			So(gotUserID, ShouldEqual, "user-1")
			So(gotParams, ShouldResemble, params)
		})
	})
}

func TestGetExpiredAnnouncements(t *testing.T) {
	Convey("Given an admin service", t, func() {
		repo := &testutil.MockAnnouncementRepo{}
		srv := newTestService(repo)
		params := pagination.NewParams(1, 20)

		Convey("When the repository returns an error", func() {
			repo.GetExpiredAnnouncementsFn = func(_ context.Context, _ pagination.Params) ([]*admindomain.Announcement, int, error) {
				return nil, 0, testutil.ErrDBUnexpected
			}
			_, _, err := srv.GetExpiredAnnouncements(context.Background(), params)
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "db connection lost")
		})

		Convey("When it succeeds", func() {
			want := []*admindomain.Announcement{{ID: "announcement-1"}}
			repo.GetExpiredAnnouncementsFn = func(_ context.Context, _ pagination.Params) ([]*admindomain.Announcement, int, error) {
				return want, 7, nil
			}
			got, total, err := srv.GetExpiredAnnouncements(context.Background(), params)
			So(err, ShouldBeNil)
			So(got, ShouldResemble, want)
			So(total, ShouldEqual, 7)
		})
	})
}
