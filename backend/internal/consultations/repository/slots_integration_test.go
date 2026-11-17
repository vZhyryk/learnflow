//go:build integration

package consultationsrepository

import (
	"context"
	"testing"
	"time"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/shared/repository"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

func newIntegrationRepo(tx pgx.Tx) *Repository {
	return &Repository{repository.BaseRepository{DB: tx}}
}

// insertBooking stores a brief for the slot and a booking of the given status on it; it returns the brief ID.
func insertBooking(ctx context.Context, tx pgx.Tx, userID, slotID, status string) (string, error) {
	var briefID string
	err := tx.QueryRow(ctx,
		`INSERT INTO consultation_briefs (user_id, slot_id, goal_type, goal, context) VALUES ($1, $2, 'analyze_situation', 'goal', 'context') RETURNING id`, userID, slotID).Scan(&briefID)
	So(err, ShouldBeNil)

	_, err = tx.Exec(ctx,
		`INSERT INTO consultation_bookings (brief_id, user_id, slot_id, status, scheduled_at) VALUES ($1, $2, $3, $4, now())`,
		briefID, userID, slotID, status)

	return briefID, err
}

func day(s string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	So(err, ShouldBeNil)

	return d
}

func TestSlotsRepository_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a consultations repository backed by real Postgres", t, func() {
		Convey("GetAvailableSlots returns only free slots of the range, ordered by date and time", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				late := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-02", "11:00", "available")
				early := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "available")
				testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "11:00", "blocked")
				testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "13:00", "booked")
				testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-06-01", "09:00", "available")

				got, total, err := repo.GetAvailableSlots(ctx, day("2031-05-01"), day("2031-05-31"), nil)

				So(err, ShouldBeNil)
				So(total, ShouldEqual, 2)
				So(got, ShouldHaveLength, 2)
				So(got[0].ID, ShouldEqual, early)
				So(got[0].StartTime, ShouldEqual, "09:00")
				So(got[0].DurationMinutes, ShouldEqual, 120)
				So(got[1].ID, ShouldEqual, late)
			})
		})

		Convey("GetAllSlots lists every status and attaches the live booking to a booked slot only", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				free := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "available")
				booked := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "11:00", "booked")
				testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "13:00", "blocked")
				briefID, err := insertBooking(ctx, tx, userID, booked, "confirmed")
				So(err, ShouldBeNil)
				_, err = insertBooking(ctx, tx, userID, free, "cancelled")
				So(err, ShouldBeNil)

				got, total, err := repo.GetAllSlots(ctx, day("2031-05-01"), day("2031-05-01"), nil)

				So(err, ShouldBeNil)
				So(total, ShouldEqual, 3)
				So(got, ShouldHaveLength, 3)
				So(got[0].ID, ShouldEqual, free)
				So(got[0].Booking, ShouldBeNil)
				So(got[1].Status, ShouldEqual, consultationsdomain.SlotStatusBooked)
				So(got[1].Booking, ShouldResemble, &consultationsdomain.SlotBooking{BriefID: briefID, UserID: userID})
				So(got[2].Booking, ShouldBeNil)
			})
		})

		Convey("UpdateSlotsStatus blocks slots, records the admin, and refuses to touch a booked slot", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				adminID := testutil.InsertRandomTestUser(t, tx)
				first := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "available")
				second := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "11:00", "available")
				booked := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "13:00", "booked")

				err := repo.UpdateSlotsStatus(ctx, []string{first, second}, consultationsdomain.SlotStatusBlocked, adminID)
				So(err, ShouldBeNil)

				locked, err := repo.GetSlotsByIDsForUpdate(ctx, []string{second, first})
				So(err, ShouldBeNil)
				So(locked, ShouldHaveLength, 2)
				for _, slot := range locked {
					So(slot.Status, ShouldEqual, consultationsdomain.SlotStatusBlocked)
					So(slot.UpdatedBy, ShouldNotBeNil)
					So(*slot.UpdatedBy, ShouldEqual, adminID)
				}

				err = repo.UpdateSlotsStatus(ctx, []string{booked}, consultationsdomain.SlotStatusBlocked, adminID)
				So(err, ShouldNotBeNil)
				So(err.Error(), ShouldContainSubstring, "updated 0 of 1")
			})
		})

		Convey("A slot cannot hold two live bookings, but can be booked again after a cancellation", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				userID := testutil.InsertRandomTestUser(t, tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				slot := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "booked")

				_, err := insertBooking(ctx, tx, userID, slot, "cancelled")
				So(err, ShouldBeNil)
				_, err = insertBooking(ctx, tx, userID, slot, "confirmed")
				So(err, ShouldBeNil)

				_, err = tx.Exec(ctx, "SAVEPOINT second_live")
				So(err, ShouldBeNil)
				_, err = insertBooking(ctx, tx, userID, slot, "created")
				So(err, ShouldNotBeNil)
				So(db.IsUniqueViolation(err, "idx_consultation_bookings_slot_id_active_unique"), ShouldBeTrue)
			})
		})

		Convey("Two consultants can hold the same time, and the consultant filter narrows the list", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				first := testutil.InsertRandomTestUser(t, tx)
				second := testutil.InsertRandomTestUser(t, tx)
				firstSlot := testutil.InsertTestConsultationSlot(t, tx, first, "2031-05-01", "09:00", "available")
				testutil.InsertTestConsultationSlot(t, tx, second, "2031-05-01", "09:00", "available")

				all, total, err := repo.GetAvailableSlots(ctx, day("2031-05-01"), day("2031-05-01"), nil)
				So(err, ShouldBeNil)
				So(total, ShouldEqual, 2)
				So(all, ShouldHaveLength, 2)

				mine, total, err := repo.GetAvailableSlots(ctx, day("2031-05-01"), day("2031-05-01"), &first)
				So(err, ShouldBeNil)
				So(total, ShouldEqual, 1)
				So(mine, ShouldHaveLength, 1)
				So(mine[0].ID, ShouldEqual, firstSlot)
				So(mine[0].ConsultantID, ShouldEqual, first)
			})
		})

		Convey("CreateSlotsIfMissing is idempotent and keeps blocked slots untouched", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				blocked := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "blocked")
				dates := []time.Time{day("2031-05-01"), day("2031-05-01"), day("2031-05-02")}
				starts := []string{"09:00", "11:00", "09:00"}

				So(repo.CreateSlotsIfMissing(ctx, consultantID, dates, starts, 120), ShouldBeNil)
				So(repo.CreateSlotsIfMissing(ctx, consultantID, dates, starts, 120), ShouldBeNil)

				got, total, err := repo.GetAllSlots(ctx, day("2031-05-01"), day("2031-05-02"), &consultantID)
				So(err, ShouldBeNil)
				So(total, ShouldEqual, 3)
				So(got, ShouldHaveLength, 3)
				So(got[0].ID, ShouldEqual, blocked)
				So(got[0].Status, ShouldEqual, consultationsdomain.SlotStatusBlocked)
				So(got[1].Status, ShouldEqual, consultationsdomain.SlotStatusAvailable)
				So(got[1].UpdatedBy, ShouldBeNil)
			})
		})

		Convey("GetConsultants returns only active admins with their names", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				admin := testutil.InsertRandomTestUser(t, tx)
				plainUser := testutil.InsertRandomTestUser(t, tx)
				blocked := testutil.InsertRandomTestUser(t, tx)
				_, err := tx.Exec(ctx, `UPDATE users SET role = 'admin' WHERE id = $1`, admin)
				So(err, ShouldBeNil)
				_, err = tx.Exec(ctx, `UPDATE users SET role = 'admin', status = 'blocked' WHERE id = $1`, blocked)
				So(err, ShouldBeNil)
				_, err = tx.Exec(ctx,
					`INSERT INTO user_profiles (user_id, first_name, last_name) VALUES ($1, 'Anna', 'Nowak')
					 ON CONFLICT (user_id) DO UPDATE SET first_name = 'Anna', last_name = 'Nowak'`, admin)
				So(err, ShouldBeNil)

				all, err := repo.GetConsultants(ctx)
				So(err, ShouldBeNil)

				var got []*consultationsdomain.Consultant
				for _, c := range all {
					if c.ID == admin || c.ID == plainUser || c.ID == blocked {
						got = append(got, c)
					}
				}
				So(got, ShouldHaveLength, 1)
				So(got[0], ShouldResemble, &consultationsdomain.Consultant{ID: admin, FirstName: "Anna", LastName: "Nowak"})
			})
		})

		Convey("GetSlotsByIDsForUpdate ignores unknown ids", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				known := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "available")

				got, err := repo.GetSlotsByIDsForUpdate(ctx, []string{known, "99999999-9999-4999-8999-999999999999"})

				So(err, ShouldBeNil)
				So(got, ShouldHaveLength, 1)
				So(got[0].ID, ShouldEqual, known)
			})
		})
	})
}
