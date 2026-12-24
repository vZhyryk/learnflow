package consultationshttp_test

import (
	"context"
	"net/http"
	"testing"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

const adminBookingsPath = "/v1/admin/consultations/bookings"

// testBookingIDAction covers the routes that act on a booking by the {id} path value and the session user:
// the id and user reach the service, a bad id is 400, and the service errors map to their statuses.
func testBookingIDAction(t *testing.T, pathFor func(id string) string, bind func(*mockService, func(id, by string) error)) {
	Convey("PUT "+pathFor("{id}"), t, func() {
		var gotID, gotBy string
		var svcErr error
		svc := &mockService{}
		bind(svc, func(id, by string) error {
			gotID, gotBy = id, by
			return svcErr
		})
		serve := func(id string) int {
			f := newHTTPFixture(svc, http.MethodPut, pathFor(id))
			return testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq("", nil))).Code
		}

		Convey("A valid id → 200, with the id from the path and the user from the session", func() {
			So(serve(bookingUUID), ShouldEqual, http.StatusOK)
			So(gotID, ShouldEqual, bookingUUID)
			So(gotBy, ShouldEqual, adminID)
		})

		Convey("An id that is not a UUID → 400, the service is not called", func() {
			So(serve("x"), ShouldEqual, http.StatusBadRequest)
			So(gotID, ShouldBeEmpty)
		})

		Convey("An unknown booking → 404", func() {
			svcErr = consultationsdomain.ErrBookingNotFound
			So(serve(bookingUUID), ShouldEqual, http.StatusNotFound)
		})

		Convey("A booking that starts too soon to be cancelled → 409", func() {
			svcErr = consultationsdomain.ErrCancelTooLate
			So(serve(bookingUUID), ShouldEqual, http.StatusConflict)
		})

		Convey("A booking whose state does not allow the action → 409", func() {
			svcErr = consultationsdomain.ErrBookingInvalidState
			So(serve(bookingUUID), ShouldEqual, http.StatusConflict)
		})

		Convey("A consultation that is not finished yet → 409", func() {
			svcErr = consultationsdomain.ErrConsultationNotFinished
			So(serve(bookingUUID), ShouldEqual, http.StatusConflict)
		})

		Convey("An unexpected service error → 500", func() {
			svcErr = testutil.ErrDBUnexpected
			So(serve(bookingUUID), ShouldEqual, http.StatusInternalServerError)
		})
	})
}

func TestConfirmBookingRoute(t *testing.T) {
	testBookingIDAction(t, func(id string) string { return bookingsPath + "/" + id + "/confirm" },
		func(svc *mockService, fn func(id, by string) error) {
			svc.confirmBooking = func(_ context.Context, id, by string) error { return fn(id, by) }
		})
}

func TestCancelBookingByUserRoute(t *testing.T) {
	testBookingIDAction(t, func(id string) string { return bookingsPath + "/" + id + "/cancel" },
		func(svc *mockService, fn func(id, by string) error) {
			svc.cancelBookingByUser = func(_ context.Context, id, by string) error { return fn(id, by) }
		})
}

func TestCancelBookingByAdminRoute(t *testing.T) {
	testBookingIDAction(t, func(id string) string { return adminBookingsPath + "/" + id + "/cancel" },
		func(svc *mockService, fn func(id, by string) error) {
			svc.cancelBookingByAdmin = func(_ context.Context, id, by string) error { return fn(id, by) }
		})
}

func TestCompleteBookingRoute(t *testing.T) {
	testBookingIDAction(t, func(id string) string { return bookingsPath + "/" + id + "/complete" },
		func(svc *mockService, fn func(id, by string) error) {
			svc.completeBooking = func(_ context.Context, id, by string) error { return fn(id, by) }
		})
}

func TestSetNoShowBookingRoute(t *testing.T) {
	testBookingIDAction(t, func(id string) string { return bookingsPath + "/" + id + "/no_show" },
		func(svc *mockService, fn func(id, by string) error) {
			svc.setNoShowBooking = func(_ context.Context, id, by string) error { return fn(id, by) }
		})
}

func TestRescheduleBookingRoute(t *testing.T) {
	Convey("PATCH "+bookingsPath+"/{id}", t, func() {
		var got consultationsdomain.RescheduleBookingRequest
		var svcErr error
		svc := &mockService{rescheduleBooking: func(_ context.Context, req consultationsdomain.RescheduleBookingRequest) error {
			got = req
			return svcErr
		}}
		serve := func(id, body string) int {
			f := newHTTPFixture(svc, http.MethodPatch, bookingsPath+"/"+id)
			return testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(body, nil))).Code
		}
		valid := `{"slot_id":"` + slotUUID + `"}`

		Convey("A valid request → 200 with the ids from the path, the body and the session", func() {
			So(serve(bookingUUID, valid), ShouldEqual, http.StatusOK)
			So(got.BookingID, ShouldEqual, bookingUUID)
			So(got.SlotID, ShouldEqual, slotUUID)
			So(got.UserID, ShouldEqual, adminID)
		})

		Convey("A booking id or slot id that is not a UUID → 400", func() {
			So(serve("x", valid), ShouldEqual, http.StatusBadRequest)
			So(serve(bookingUUID, `{"slot_id":"x"}`), ShouldEqual, http.StatusBadRequest)
		})

		Convey("An unknown booking → 404", func() {
			svcErr = consultationsdomain.ErrBookingNotFound
			So(serve(bookingUUID, valid), ShouldEqual, http.StatusNotFound)
		})

		Convey("An inactive client or consultant → 404", func() {
			svcErr = consultationsdomain.ErrUserNotFound
			So(serve(bookingUUID, valid), ShouldEqual, http.StatusNotFound)
		})

		Convey("A booking that is too close or a slot that is taken → 409", func() {
			svcErr = consultationsdomain.ErrRescheduleTooLate
			So(serve(bookingUUID, valid), ShouldEqual, http.StatusConflict)

			svcErr = consultationsdomain.ErrBookingNotReschedulable
			So(serve(bookingUUID, valid), ShouldEqual, http.StatusConflict)

			svcErr = consultationsdomain.ErrSlotNotAvailable
			So(serve(bookingUUID, valid), ShouldEqual, http.StatusConflict)
		})

		Convey("The same slot → 422", func() {
			svcErr = consultationsdomain.ErrSameSlot
			So(serve(bookingUUID, valid), ShouldEqual, http.StatusUnprocessableEntity)
		})

		Convey("An unexpected service error → 500", func() {
			svcErr = testutil.ErrDBUnexpected
			So(serve(bookingUUID, valid), ShouldEqual, http.StatusInternalServerError)
		})
	})
}

func TestGetUserBookingsRoute(t *testing.T) {
	Convey("GET "+bookingsPath, t, func() {
		var gotUser string
		var gotParams pagination.Params
		var svcErr error
		svc := &mockService{getUserBookings: func(_ context.Context, user string, params pagination.Params) ([]*consultationsdomain.UserBooking, int, error) {
			gotUser, gotParams = user, params
			return []*consultationsdomain.UserBooking{{ID: "b1"}, {ID: "b2"}}, 7, svcErr
		}}
		f := newHTTPFixture(svc, http.MethodGet, bookingsPath)

		Convey("It lists the session user's bookings with the total", func() {
			w := testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq("", map[string]string{"page": "2", "page_size": "5"})))

			So(w.Code, ShouldEqual, http.StatusOK)
			So(gotUser, ShouldEqual, adminID)
			So(gotParams, ShouldResemble, pagination.NewParams(2, 5))
			body := testutil.DecodeBody(t, w.Body.Bytes())
			So(body["result"], ShouldHaveLength, 2)
			So(body["count"], ShouldEqual, 7)
		})

		Convey("An unexpected service error → 500", func() {
			svcErr = testutil.ErrDBUnexpected
			So(testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq("", nil))).Code, ShouldEqual, http.StatusInternalServerError)
		})
	})
}

func TestGetAdminBookingsRoute(t *testing.T) {
	Convey("POST "+adminBookingsPath, t, func() {
		var got consultationsdomain.GetAdminBookingFilters
		var svcErr error
		svc := &mockService{getAdminBookings: func(_ context.Context, filters consultationsdomain.GetAdminBookingFilters, _ pagination.Params) ([]*consultationsdomain.AdminBooking, int, error) {
			got = filters
			return []*consultationsdomain.AdminBooking{{ID: "b1"}}, 1, svcErr
		}}
		f := newHTTPFixture(svc, http.MethodPost, adminBookingsPath)

		Convey("It passes the filters and the session admin to the service", func() {
			w := testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(`{"confirmed_at":true,"cancelled_at":false}`, nil)))

			So(w.Code, ShouldEqual, http.StatusOK)
			So(got.ConsultantID, ShouldNotBeNil)
			So(*got.ConsultantID, ShouldEqual, adminID)
			So(got.IsConfirmedFilterAdded, ShouldNotBeNil)
			So(*got.IsConfirmedFilterAdded, ShouldBeTrue)
			So(got.IsCanceledFilterAdded, ShouldNotBeNil)
			So(*got.IsCanceledFilterAdded, ShouldBeFalse)
			So(got.IsCompletedFilterAdded, ShouldBeNil)
			So(testutil.DecodeBody(t, w.Body.Bytes())["count"], ShouldEqual, 1)
		})

		Convey("A consultant_id in the body is ignored: the list stays on the admin's own slots", func() {
			w := testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(`{"consultant_id":"`+slotUUID+`"}`, nil)))

			So(w.Code, ShouldEqual, http.StatusOK)
			So(*got.ConsultantID, ShouldEqual, adminID)
		})

		Convey("An unknown filter field → 400", func() {
			So(testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(`{"nope":true}`, nil))).Code, ShouldEqual, http.StatusBadRequest)
		})

		Convey("An unexpected service error → 500", func() {
			svcErr = testutil.ErrDBUnexpected
			So(testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(`{}`, nil))).Code, ShouldEqual, http.StatusInternalServerError)
		})
	})
}

func TestGetAllAdminBookingsRoute(t *testing.T) {
	Convey("POST "+adminBookingsPath+"/all", t, func() {
		var got consultationsdomain.GetAdminBookingFilters
		var called bool
		var svcErr error
		svc := &mockService{getAdminBookings: func(_ context.Context, filters consultationsdomain.GetAdminBookingFilters, _ pagination.Params) ([]*consultationsdomain.AdminBooking, int, error) {
			got, called = filters, true
			return []*consultationsdomain.AdminBooking{{ID: "b1"}, {ID: "b2"}}, 2, svcErr
		}}
		f := newHTTPFixture(svc, http.MethodPost, adminBookingsPath+"/all")

		Convey("Without consultant_id it lists every consultant, not the session admin's slots", func() {
			w := testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(`{"completed_at":true}`, nil)))

			So(w.Code, ShouldEqual, http.StatusOK)
			So(got.ConsultantID, ShouldBeNil)
			So(got.IsCompletedFilterAdded, ShouldNotBeNil)
			So(*got.IsCompletedFilterAdded, ShouldBeTrue)
			So(testutil.DecodeBody(t, w.Body.Bytes())["count"], ShouldEqual, 2)
		})

		Convey("A consultant_id narrows it to that consultant", func() {
			w := testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(`{"consultant_id":"`+slotUUID+`"}`, nil)))

			So(w.Code, ShouldEqual, http.StatusOK)
			So(got.ConsultantID, ShouldNotBeNil)
			So(*got.ConsultantID, ShouldEqual, slotUUID)
		})

		Convey("A consultant_id that is not a UUID → 400 and the service is not called", func() {
			w := testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(`{"consultant_id":"x"}`, nil)))

			So(w.Code, ShouldEqual, http.StatusBadRequest)
			So(called, ShouldBeFalse)
		})

		Convey("An unexpected service error → 500", func() {
			svcErr = testutil.ErrDBUnexpected
			So(testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(`{}`, nil))).Code, ShouldEqual, http.StatusInternalServerError)
		})
	})
}

func TestAddNotesToBookingRoute(t *testing.T) {
	Convey("POST "+adminBookingsPath+"/{id}/notes", t, func() {
		var got consultationsdomain.AddBookingNotesRequest
		var svcErr error
		svc := &mockService{addNotesToBooking: func(_ context.Context, req consultationsdomain.AddBookingNotesRequest) error {
			got = req
			return svcErr
		}}
		serve := func(id, body string) int {
			f := newHTTPFixture(svc, http.MethodPost, adminBookingsPath+"/"+id+"/notes")
			return testutil.ServeHTTP(f.Mux, withAdmin(f.NewReq(body, nil))).Code
		}

		Convey("Valid notes → 200 with the ids from the path and the session", func() {
			So(serve(bookingUUID, `{"notes":"call at noon"}`), ShouldEqual, http.StatusOK)
			So(got.BookingID, ShouldEqual, bookingUUID)
			So(got.AdminUserID, ShouldEqual, adminID)
			So(got.Notes, ShouldEqual, "call at noon")
		})

		Convey("Empty notes or a booking id that is not a UUID → 400", func() {
			So(serve(bookingUUID, `{"notes":"  "}`), ShouldEqual, http.StatusBadRequest)
			So(serve("x", `{"notes":"ok"}`), ShouldEqual, http.StatusBadRequest)
		})

		Convey("An unknown booking → 404", func() {
			svcErr = consultationsdomain.ErrBookingNotFound
			So(serve(bookingUUID, `{"notes":"ok"}`), ShouldEqual, http.StatusNotFound)
		})
	})
}
