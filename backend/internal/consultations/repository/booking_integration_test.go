//go:build integration

package consultationsrepository

import (
	"context"
	"errors"
	"testing"
	"time"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

const unknownUUID = "00000000-0000-4000-8000-000000000000"

func newBrief(userID, slotID string) *consultationsdomain.Brief {
	return &consultationsdomain.Brief{
		UserID:   userID,
		SlotID:   slotID,
		GoalType: consultationsdomain.AnalyzeSituationBriefGoal,
		Goal:     "understand what went wrong",
		Context:  "a long context of the situation",
	}
}

func TestSlotLookupAndBooking_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a consultations repository backed by real Postgres", t, func() {
		Convey("GetSlotByID returns the slot, and ErrSlotNotFound for an unknown id", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				slotID := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "available")

				slot, err := repo.GetSlotByID(ctx, slotID)
				So(err, ShouldBeNil)
				So(slot.ID, ShouldEqual, slotID)
				So(slot.ConsultantID, ShouldEqual, consultantID)
				So(slot.StartTime, ShouldEqual, "09:00")
				So(slot.Status, ShouldEqual, consultationsdomain.SlotStatusAvailable)

				_, err = repo.GetSlotByID(ctx, unknownUUID)
				So(errors.Is(err, consultationsdomain.ErrSlotNotFound), ShouldBeTrue)
			})
		})

		Convey("ScheduleBookSlot books an available slot once and records who booked it", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				slotID := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "available")

				So(repo.ScheduleBookSlot(ctx, slotID, userID), ShouldBeNil)

				slot, err := repo.GetSlotByID(ctx, slotID)
				So(err, ShouldBeNil)
				So(slot.Status, ShouldEqual, consultationsdomain.SlotStatusBooked)
				So(slot.UpdatedBy, ShouldNotBeNil)
				So(*slot.UpdatedBy, ShouldEqual, userID)

				err = repo.ScheduleBookSlot(ctx, slotID, userID)
				So(errors.Is(err, consultationsdomain.ErrSlotNotAvailable), ShouldBeTrue)
			})
		})

		Convey("ScheduleBookSlot refuses a blocked slot and an unknown slot", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				blocked := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "blocked")

				err := repo.ScheduleBookSlot(ctx, blocked, userID)
				So(errors.Is(err, consultationsdomain.ErrSlotNotAvailable), ShouldBeTrue)

				err = repo.ScheduleBookSlot(ctx, unknownUUID, userID)
				So(errors.Is(err, consultationsdomain.ErrSlotNotAvailable), ShouldBeTrue)
			})
		})
	})
}

func TestBookingRows_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a consultations repository backed by real Postgres", t, func() {
		Convey("CreateBrief and CreateBooking store the rows, and the booking starts as created", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				slotID := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "booked")

				brief, err := repo.CreateBrief(ctx, newBrief(userID, slotID))
				So(err, ShouldBeNil)
				So(brief.ID, ShouldNotBeEmpty)
				So(brief.UserID, ShouldEqual, userID)
				So(brief.SlotID, ShouldEqual, slotID)
				So(brief.GoalType, ShouldEqual, consultationsdomain.AnalyzeSituationBriefGoal)
				So(brief.ReviewNotes, ShouldBeNil)

				scheduledAt := time.Date(2031, 5, 1, 9, 0, 0, 0, time.UTC)
				booking, err := repo.CreateBooking(ctx, &consultationsdomain.Booking{
					BriefID: brief.ID, UserID: userID, SlotID: slotID, ScheduledAt: scheduledAt,
				})
				So(err, ShouldBeNil)
				So(booking.ID, ShouldNotBeEmpty)
				So(booking.BriefID, ShouldEqual, brief.ID)
				So(booking.Status, ShouldEqual, consultationsdomain.CreatedBookingStatus)
				So(booking.PaymentID, ShouldBeNil)
				So(booking.ScheduledAt.Equal(scheduledAt), ShouldBeTrue)
			})
		})

		Convey("A brief can have only one live booking", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				slotID := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "booked")
				brief, err := repo.CreateBrief(ctx, newBrief(userID, slotID))
				So(err, ShouldBeNil)
				scheduledAt := time.Date(2031, 5, 1, 9, 0, 0, 0, time.UTC)
				booking := &consultationsdomain.Booking{BriefID: brief.ID, UserID: userID, SlotID: slotID, ScheduledAt: scheduledAt}

				_, err = repo.CreateBooking(ctx, booking)
				So(err, ShouldBeNil)

				_, err = repo.CreateBooking(ctx, booking)
				So(err, ShouldNotBeNil)
				So(errors.Is(err, consultationsdomain.ErrBriefIsUsed), ShouldBeTrue)
			})
		})
	})
}

func TestBriefs_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a consultations repository backed by real Postgres", t, func() {
		Convey("UpdateContextBrief changes the owner's brief and refuses another user's", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				owner := testutil.InsertRandomTestUser(t, tx)
				stranger := testutil.InsertRandomTestUser(t, tx)
				slotID := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "booked")
				brief, err := repo.CreateBrief(ctx, newBrief(owner, slotID))
				So(err, ShouldBeNil)

				update := *brief
				update.GoalType = consultationsdomain.CheckPartnerBriefGoal
				update.Goal = "check my partner honestly"
				update.Context = "a new and longer context"
				So(repo.UpdateContextBrief(ctx, update), ShouldBeNil)

				var goalType, goal, text string
				err = tx.QueryRow(ctx, `SELECT goal_type, goal, context FROM consultation_briefs WHERE id = $1`, brief.ID).Scan(&goalType, &goal, &text)
				So(err, ShouldBeNil)
				So(goalType, ShouldEqual, "check_partner")
				So(goal, ShouldEqual, "check my partner honestly")
				So(text, ShouldEqual, "a new and longer context")

				update.UserID = stranger
				err = repo.UpdateContextBrief(ctx, update)
				So(errors.Is(err, consultationsdomain.ErrBriefNotFound), ShouldBeTrue)
			})
		})

		Convey("The database refuses a brief with an unknown goal type or an empty goal", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				owner := testutil.InsertRandomTestUser(t, tx)
				slotID := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "booked")

				_, err := tx.Exec(ctx, "SAVEPOINT before_null")
				So(err, ShouldBeNil)
				_, err = tx.Exec(ctx, `INSERT INTO consultation_briefs (user_id, slot_id, goal_type, goal, context) VALUES ($1, $2, 'analyze_situation', NULL, 'c')`, owner, slotID)
				So(err, ShouldNotBeNil)
				_, err = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT before_null")
				So(err, ShouldBeNil)

				bad := newBrief(owner, slotID)
				bad.GoalType = "bogus"
				_, err = repo.CreateBrief(ctx, bad)
				So(err, ShouldNotBeNil)
				So(err.Error(), ShouldContainSubstring, "consultation_briefs_goal_type_check")
			})
		})

		Convey("AddNotesToBrief stores the notes, and ErrBriefNotFound for an unknown brief", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				owner := testutil.InsertRandomTestUser(t, tx)
				slotID := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "booked")
				brief, err := repo.CreateBrief(ctx, newBrief(owner, slotID))
				So(err, ShouldBeNil)

				stranger := testutil.InsertRandomTestUser(t, tx)
				So(errors.Is(repo.AddNotesToBrief(ctx, "x", brief.ID, stranger), consultationsdomain.ErrBriefNotFound), ShouldBeTrue)

				So(repo.AddNotesToBrief(ctx, "ask about the history", brief.ID, consultantID), ShouldBeNil)

				var notes *string
				err = tx.QueryRow(ctx, `SELECT review_notes FROM consultation_briefs WHERE id = $1`, brief.ID).Scan(&notes)
				So(err, ShouldBeNil)
				So(notes, ShouldNotBeNil)
				So(*notes, ShouldEqual, "ask about the history")

				err = repo.AddNotesToBrief(ctx, "x", unknownUUID, consultantID)
				So(errors.Is(err, consultationsdomain.ErrBriefNotFound), ShouldBeTrue)
			})
		})
	})
}

func TestBriefAndBookingLookup_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a consultations repository backed by real Postgres", t, func() {
		Convey("GetBriefByID and GetBookingByBriefID find the rows of a stored booking", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				slotID := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "booked")
				brief, err := repo.CreateBrief(ctx, newBrief(userID, slotID))
				So(err, ShouldBeNil)
				booking, err := repo.CreateBooking(ctx, &consultationsdomain.Booking{
					BriefID: brief.ID, UserID: userID, SlotID: slotID, ScheduledAt: time.Date(2031, 5, 1, 9, 0, 0, 0, time.UTC),
				})
				So(err, ShouldBeNil)

				gotBrief, err := repo.GetBriefByID(ctx, brief.ID)
				So(err, ShouldBeNil)
				So(gotBrief.ID, ShouldEqual, brief.ID)
				So(gotBrief.UserID, ShouldEqual, userID)
				So(gotBrief.SlotID, ShouldEqual, slotID)
				So(gotBrief.Goal, ShouldEqual, brief.Goal)

				gotBooking, err := repo.GetBookingByBriefID(ctx, brief.ID)
				So(err, ShouldBeNil)
				So(gotBooking.ID, ShouldEqual, booking.ID)
				So(gotBooking.BriefID, ShouldEqual, brief.ID)
				So(gotBooking.Status, ShouldEqual, consultationsdomain.CreatedBookingStatus)
			})
		})

		Convey("Unknown ids are reported as not found", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)

				_, err := repo.GetBriefByID(ctx, unknownUUID)
				So(errors.Is(err, consultationsdomain.ErrBriefNotFound), ShouldBeTrue)

				_, err = repo.GetBookingByBriefID(ctx, unknownUUID)
				So(errors.Is(err, consultationsdomain.ErrBookingNotFound), ShouldBeTrue)
			})
		})
	})
}
