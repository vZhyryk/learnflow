package consultationshttp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

const (
	briefsPath = "/v1/consultations/briefs"
	slotUUID   = "11111111-1111-4111-8111-111111111111"
	briefUUID  = "44444444-4444-4444-8444-444444444444"
)

func mustJSON(v map[string]string) string {
	body, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}

	return string(body)
}

func briefBody(slotID, goalType, goal string, contextLen int) string {
	return mustJSON(map[string]string{
		"slot_id":   slotID,
		"goal_type": goalType,
		"goal":      goal,
		"context":   strings.Repeat("c", contextLen),
	})
}

const validGoal = "understand what went wrong"

func TestUpdateBriefRoute(t *testing.T) {
	Convey("PATCH "+briefsPath+"/{id}", t, func() {
		var got consultationsdomain.UpdateBriefContextRequest
		var svcErr error
		svc := &mockService{updateContext: func(_ context.Context, req consultationsdomain.UpdateBriefContextRequest) error {
			got = req
			return svcErr
		}}
		f := newHTTPFixture(svc, http.MethodPatch, briefsPath+"/"+briefUUID)
		body := mustJSON(map[string]string{"goal_type": "check_partner", "goal": validGoal, "context": strings.Repeat("c", 500)})

		Convey("A valid update → 200 with ids from the path and the session", func() {
			w := testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(body, nil)))

			So(w.Code, ShouldEqual, http.StatusOK)
			So(got.BriefID, ShouldEqual, briefUUID)
			So(got.UserID, ShouldEqual, adminID)
		})

		Convey("An unknown brief → 404", func() {
			svcErr = consultationsdomain.ErrBriefNotFound
			So(testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(body, nil))).Code, ShouldEqual, http.StatusNotFound)
		})

		Convey("A booking that is cancelled or no longer editable → 409", func() {
			svcErr = consultationsdomain.ErrCanceledBooking
			So(testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(body, nil))).Code, ShouldEqual, http.StatusConflict)

			svcErr = consultationsdomain.ErrBookingNotEditable
			So(testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(body, nil))).Code, ShouldEqual, http.StatusConflict)
		})

		Convey("A brief id that is not a UUID → 400", func() {
			bad := newHTTPFixture(svc, http.MethodPatch, briefsPath+"/x")
			So(testutil.ServeHTTP(bad.Mux, withAdmin(bad.NewReq(body, nil))).Code, ShouldEqual, http.StatusBadRequest)
		})
	})
}

func TestAddBriefNotesRoute(t *testing.T) {
	Convey("POST /v1/admin/consultations/briefs/{id}/notes", t, func() {
		var got consultationsdomain.AddBriefNotesRequest
		var svcErr error
		svc := &mockService{addNotes: func(_ context.Context, req consultationsdomain.AddBriefNotesRequest) error {
			got = req
			return svcErr
		}}
		path := "/v1/admin/consultations/briefs/" + briefUUID + "/notes"
		f := newHTTPFixture(svc, http.MethodPost, path)

		Convey("Valid notes → 200 with ids from the path and the session", func() {
			w := testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(`{"review_notes":"ask about history"}`, nil)))

			So(w.Code, ShouldEqual, http.StatusOK)
			So(got.BriefID, ShouldEqual, briefUUID)
			So(got.AdminUserID, ShouldEqual, adminID)
			So(got.ReviewNotes, ShouldEqual, "ask about history")
		})

		Convey("Empty notes → 400", func() {
			So(testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(`{"review_notes":"  "}`, nil))).Code, ShouldEqual, http.StatusBadRequest)
		})

		Convey("An unknown brief → 404", func() {
			svcErr = consultationsdomain.ErrBriefNotFound
			So(testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(`{"review_notes":"ok"}`, nil))).Code, ShouldEqual, http.StatusNotFound)
		})
	})
}
