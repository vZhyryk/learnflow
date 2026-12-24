//go:build integration

package consultationshttp_test

import (
	"context"
	"encoding/json"
	activityrepository "learnflow_backend/internal/activity/repository"
	auditrepository "learnflow_backend/internal/audit/repository"
	authdomain "learnflow_backend/internal/auth/domain"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	consultationsrepository "learnflow_backend/internal/consultations/repository"
	consultationsservice "learnflow_backend/internal/consultations/service"
	consultationshttp "learnflow_backend/internal/consultations/transport/http"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	appcontext "learnflow_backend/internal/shared/context"
	"learnflow_backend/internal/shared/testutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/justinas/alice"
	. "github.com/smartystreets/goconvey/convey" //nolint:staticcheck
)

// asUser stands in for the JWT middleware.
func asUser(id string) alice.Chain {
	return alice.New(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(appcontext.WithUser(r.Context(), &authdomain.User{ID: id})))
		})
	})
}

func TestConsultationFlowOverHTTP_Integration(t *testing.T) {
	Convey("Given a consultant with two free slots and a client, over the real routes", t, func() {
		ctx := context.Background()
		pool := testutil.NewTestPool(t)
		consultant := testutil.InsertTestUser(t, pool, testutil.RandomTestEmail(t, "flow-consultant"))
		client := testutil.InsertTestUser(t, pool, testutil.RandomTestEmail(t, "flow-client"))
		first := testutil.InsertTestConsultationSlot(t, pool, consultant, "2041-07-01", "10:00", "available")
		second := testutil.InsertTestConsultationSlot(t, pool, consultant, "2041-07-02", "10:00", "available")

		repo := consultationsrepository.NewRepository(pool)
		schedule, err := consultationsdomain.ParseSlotSchedule(consultationsdomain.SlotScheduleConfig{
			TimeZone: consultationsdomain.SlotTimeZone, WorkingDays: "Mon", DayStart: "09:00", DayEnd: "19:00",
			DurationMinutes: consultationsdomain.DurationMinutes, HorizonDays: consultationsdomain.SlotHorizonDays,
		})
		So(err, ShouldBeNil)
		svc := consultationsservice.New(
			consultationsservice.Repos{SlotRepo: repo, BriefRepo: repo, BookingRepo: repo, ActionRepo: auditrepository.New(pool), ActivityLog: activityrepository.NewRepository(pool)},
			db.NewTransactor(pool), schedule, events.NewOutboxWriter(pool))

		mux := http.NewServeMux()
		consultationshttp.NewHTTPHandler(svc, testutil.NewTestLogger()).RegisterRoutes(mux, asUser(client), asUser(consultant), asUser(consultant))

		var bookingID string
		Reset(func() {
			for _, q := range []string{
				`DELETE FROM event_outbox WHERE aggregate_id IN (SELECT id FROM consultation_bookings WHERE user_id = $1)`,
				`DELETE FROM activity_log WHERE user_id = $1`,
				`DELETE FROM booking_reminders WHERE booking_id IN (SELECT id FROM consultation_bookings WHERE user_id = $1)`,
				`DELETE FROM consultation_bookings WHERE user_id = $1`,
				`DELETE FROM consultation_briefs WHERE user_id = $1`,
			} {
				_, execErr := pool.Exec(ctx, q, client)
				So(execErr, ShouldBeNil)
			}
			if bookingID != "" {
				testutil.DeleteAdminActionsByTarget(t, pool, bookingID)
			}
			_, execErr := pool.Exec(ctx, `DELETE FROM consultation_slots WHERE consultant_id = $1`, consultant)
			So(execErr, ShouldBeNil)
			_, execErr = pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1::uuid[])`, []string{client, consultant})
			So(execErr, ShouldBeNil)
		})

		send := func(method, path, body string) *httptest.ResponseRecorder {
			return testutil.ServeHTTP(mux, httptest.NewRequest(method, path, strings.NewReader(body)))
		}

		Convey("Book, confirm, move and cancel", func() {
			created := send(http.MethodPost, "/v1/consultations/bookings",
				`{"slot_id":"`+first+`","goal_type":"analyze_situation","goal":"`+strings.Repeat("g", consultationsdomain.MinBriefGoalLength)+`","context":"`+strings.Repeat("c", consultationsdomain.MinBriefContextLength)+`"}`)
			So(created.Code, ShouldEqual, http.StatusCreated)

			var response struct {
				ID string `json:"id"`
			}
			So(json.Unmarshal(created.Body.Bytes(), &response), ShouldBeNil)
			bookingID = response.ID

			So(send(http.MethodPut, "/v1/consultations/bookings/"+bookingID+"/confirm", "").Code, ShouldEqual, http.StatusOK)
			So(send(http.MethodPatch, "/v1/consultations/bookings/"+bookingID, `{"slot_id":"`+second+`"}`).Code, ShouldEqual, http.StatusOK)
			So(send(http.MethodPut, "/v1/consultations/bookings/"+bookingID+"/cancel", "").Code, ShouldEqual, http.StatusOK)

			So(testutil.CountRows(t, pool, `SELECT COUNT(*) FROM consultation_slots WHERE consultant_id = $1 AND status = 'available'`, consultant), ShouldEqual, 2)
		})
	})
}
