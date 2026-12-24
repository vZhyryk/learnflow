package consultationshttp_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

const (
	bookingsPath = "/v1/consultations/bookings"
	bookingUUID  = "66666666-6666-4666-8666-666666666666"
)

func TestCreateBookingRoute(t *testing.T) {
	Convey("POST "+bookingsPath, t, func() {
		var got consultationsdomain.CreateBookingRequest
		var svcErr error
		svc := &mockService{createBooking: func(_ context.Context, req consultationsdomain.CreateBookingRequest) (string, error) {
			got = req
			if svcErr != nil {
				return "", svcErr
			}
			return bookingUUID, nil
		}}
		f := newHTTPFixture(svc, http.MethodPost, bookingsPath)
		serve := func(body string) int {
			return testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(body, nil))).Code
		}
		valid := briefBody(slotUUID, "analyze_situation", validGoal, 500)

		Convey("A valid request → 201 with the booking id, user taken from the session", func() {
			w := testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(valid, nil)))

			So(w.Code, ShouldEqual, http.StatusCreated)
			So(got.UserID, ShouldEqual, adminID)
			So(got.SlotID, ShouldEqual, slotUUID)
			So(testutil.DecodeBody(t, w.Body.Bytes())["id"], ShouldEqual, bookingUUID)
		})

		Convey("A user_id in the body is rejected", func() {
			body := strings.Replace(valid, "{", `{"user_id":"`+bookingUUID+`",`, 1)

			So(serve(body), ShouldEqual, http.StatusBadRequest)
		})

		Convey("An unknown goal type → 400", func() {
			So(serve(briefBody(slotUUID, "nope", validGoal, 500)), ShouldEqual, http.StatusBadRequest)
		})

		Convey("A too short goal → 400", func() {
			So(serve(briefBody(slotUUID, "analyze_situation", "short", 500)), ShouldEqual, http.StatusBadRequest)
		})

		Convey("A too short context → 400", func() {
			So(serve(briefBody(slotUUID, "analyze_situation", validGoal, 10)), ShouldEqual, http.StatusBadRequest)
		})

		Convey("A slot id that is not a UUID → 400", func() {
			So(serve(briefBody("x", "analyze_situation", validGoal, 500)), ShouldEqual, http.StatusBadRequest)
		})

		Convey("An unknown slot → 404", func() {
			svcErr = consultationsdomain.ErrSlotNotFound
			So(serve(valid), ShouldEqual, http.StatusNotFound)
		})

		Convey("A slot that is not available → 409", func() {
			svcErr = consultationsdomain.ErrSlotNotAvailable
			So(serve(valid), ShouldEqual, http.StatusConflict)
		})

		Convey("A brief that is already used by another booking → 409", func() {
			svcErr = consultationsdomain.ErrBriefIsUsed
			So(serve(valid), ShouldEqual, http.StatusConflict)

			svcErr = consultationsdomain.ErrTooManyBookings
			So(serve(valid), ShouldEqual, http.StatusConflict)
		})

		Convey("An unexpected service error → 500", func() {
			svcErr = testutil.ErrDBUnexpected
			So(serve(valid), ShouldEqual, http.StatusInternalServerError)
		})
	})
}
