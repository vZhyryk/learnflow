//go:build integration

package consultationsservice

import (
	"context"
	"errors"
	activityrepository "learnflow_backend/internal/activity/repository"
	"strings"
	"sync"
	"testing"
	"time"

	auditdomain "learnflow_backend/internal/audit/domain"
	auditrepository "learnflow_backend/internal/audit/repository"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	consultationsrepository "learnflow_backend/internal/consultations/repository"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5/pgxpool"
	. "github.com/smartystreets/goconvey/convey"
)

// committedFixture wires the real service with a real transactor. Its rows are committed,
// because the service opens its own transaction, so they are removed on cleanup.
type committedFixture struct {
	pool         *pgxpool.Pool
	svc          *Service
	consultantID string
	adminID      string // the consultant of the fixture slots: admin actions are limited to their own slots
	userIDs      []string
}

func newCommittedFixture(t *testing.T) *committedFixture {
	t.Helper()

	pool := testutil.NewTestPool(t)
	repo := consultationsrepository.NewRepository(pool)
	f := &committedFixture{
		pool: pool,
		svc: New(Repos{SlotRepo: repo, BriefRepo: repo, BookingRepo: repo, ActionRepo: auditrepository.New(pool), ActivityLog: activityrepository.NewRepository(pool)},
			db.NewTransactor(pool), testSchedule(), events.NewOutboxWriter(pool)),
		consultantID: testutil.InsertTestUser(t, pool, testutil.RandomTestEmail(t, "cons-consultant")),
	}
	f.adminID = f.consultantID
	t.Cleanup(func() { f.cleanup(t) })

	return f
}

func (f *committedFixture) newUser(t *testing.T) string {
	t.Helper()

	id := testutil.InsertTestUser(t, f.pool, testutil.RandomTestEmail(t, "cons-user"))
	f.userIDs = append(f.userIDs, id)

	return id
}

func (f *committedFixture) slotStatus(slotID string) string {
	var status string
	So(f.pool.QueryRow(context.Background(), `SELECT status FROM consultation_slots WHERE id = $1`, slotID).Scan(&status), ShouldBeNil)

	return status
}

func (f *committedFixture) cleanup(t *testing.T) {
	ctx := context.Background()
	exec := func(query string, args ...any) {
		if _, err := f.pool.Exec(ctx, query, args...); err != nil {
			t.Logf("cleanup: %v", err)
		}
	}
	for _, query := range []string{
		`SELECT id FROM consultation_briefs WHERE user_id = ANY($1)`,
		`SELECT id FROM consultation_bookings WHERE user_id = ANY($1)`,
	} {
		rows, err := f.pool.Query(ctx, query, f.userIDs)
		if err != nil {
			t.Logf("cleanup: %v", err)
			continue
		}
		var ids []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			testutil.DeleteAdminActionsByTarget(t, f.pool, id)
		}
	}

	for _, q := range []string{
		`DELETE FROM event_outbox WHERE aggregate_type = 'booking'
			AND aggregate_id::text IN (SELECT id::text FROM consultation_bookings WHERE user_id = ANY($1))`,
		`DELETE FROM activity_log WHERE user_id = ANY($1)`,
		`DELETE FROM booking_reminders WHERE booking_id IN (SELECT id FROM consultation_bookings WHERE user_id = ANY($1))`,
		`DELETE FROM consultation_bookings WHERE user_id = ANY($1)`,
		`DELETE FROM consultation_briefs WHERE user_id = ANY($1)`,
	} {
		exec(q, f.userIDs)
	}
	exec(`DELETE FROM consultation_slots WHERE consultant_id = $1`, f.consultantID)
	exec(`DELETE FROM users WHERE id = ANY($1)`, append(f.userIDs, f.consultantID))
}

func TestCreateBookingTransaction_Integration(t *testing.T) {
	Convey("Given a booking service with a real transactor", t, func() {
		f := newCommittedFixture(t)
		ctx := context.Background()

		Convey("A failure after the slot is booked rolls the slot back", func() {
			userID := f.newUser(t)
			slotID := testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, "2041-05-01", "10:00", "available")
			req := bookingRequestFor(userID, slotID)
			req.GoalType = "bogus"

			_, err := f.svc.CreateBooking(ctx, req)

			So(err, ShouldNotBeNil)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM consultation_slots WHERE id = $1 AND status = 'available'`, slotID), ShouldEqual, 1)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM consultation_briefs WHERE user_id = $1`, userID), ShouldEqual, 0)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM consultation_bookings WHERE user_id = $1`, userID), ShouldEqual, 0)
		})
	})
}

// bookConcurrently makes n new users book the same slot at once and returns every result.
func (f *committedFixture) bookConcurrently(t *testing.T, slotID string, n int) []error {
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		userID := f.newUser(t)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.svc.CreateBooking(context.Background(), bookingRequestFor(userID, slotID))
		}()
	}
	wg.Wait()

	return errs
}

func TestCreateBookingConcurrency_Integration(t *testing.T) {
	Convey("Given a booking service with a real transactor", t, func() {
		f := newCommittedFixture(t)
		ctx := context.Background()

		Convey("Of several clients booking the same slot at once, exactly one wins", func() {
			slotID := testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, "2041-05-01", "10:00", "available")
			errs := f.bookConcurrently(t, slotID, 6)

			won := 0
			for _, err := range errs {
				if err == nil {
					won++
					continue
				}
				So(errors.Is(err, consultationsdomain.ErrSlotNotAvailable), ShouldBeTrue)
			}
			So(won, ShouldEqual, 1)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM consultation_bookings WHERE slot_id = $1`, slotID), ShouldEqual, 1)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM consultation_briefs WHERE slot_id = $1`, slotID), ShouldEqual, 1)
		})

		Convey("A slot can be booked again once its booking is cancelled by the user", func() {
			first, second := f.newUser(t), f.newUser(t)
			slotID := testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, "2041-05-01", "10:00", "available")

			bookingID, err := f.svc.CreateBooking(ctx, bookingRequestFor(first, slotID))
			So(err, ShouldBeNil)
			So(f.svc.CancelBookingByUser(ctx, bookingID, first), ShouldBeNil)

			_, err = f.svc.CreateBooking(ctx, bookingRequestFor(second, slotID))

			So(err, ShouldBeNil)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM consultation_bookings WHERE slot_id = $1`, slotID), ShouldEqual, 2)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM consultation_bookings WHERE slot_id = $1 AND status IN ('created', 'confirmed')`, slotID), ShouldEqual, 1)
		})

		Convey("A slot starting within the minimum notice is refused", func() {
			userID := f.newUser(t)
			soon := time.Now().In(f.svc.schedule.Location).Add(consultationsdomain.BookingMinNotice / 2)
			slotID := testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, soon.Format("2006-01-02"), soon.Format("15:04"), "available")

			_, err := f.svc.CreateBooking(ctx, bookingRequestFor(userID, slotID))

			So(errors.Is(err, consultationsdomain.ErrSlotNotAvailable), ShouldBeTrue)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM consultation_slots WHERE id = $1 AND status = 'available'`, slotID), ShouldEqual, 1)
		})
	})
}

func TestBriefService_Integration(t *testing.T) {
	Convey("Given a booking with its brief in a real database", t, func() {
		f := newCommittedFixture(t)
		ctx := context.Background()
		owner, stranger := f.newUser(t), f.newUser(t)
		slotID := testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, "2041-05-01", "10:00", "available")
		bookingID, err := f.svc.CreateBooking(ctx, bookingRequestFor(owner, slotID))
		So(err, ShouldBeNil)

		var briefID string
		So(f.pool.QueryRow(ctx, `SELECT brief_id FROM consultation_bookings WHERE id = $1`, bookingID).Scan(&briefID), ShouldBeNil)

		Convey("The owner updates the brief and the text is trimmed", func() {
			err := f.svc.UpdateContextBrief(ctx, consultationsdomain.UpdateBriefContextRequest{
				BriefID: briefID, UserID: owner, GoalType: consultationsdomain.CheckPartnerBriefGoal,
				Goal: "  check my partner honestly  ", Context: "  " + strings.Repeat("n", 500) + "  ",
			})
			So(err, ShouldBeNil)

			var goalType, goal, text string
			So(f.pool.QueryRow(ctx, `SELECT goal_type, goal, context FROM consultation_briefs WHERE id = $1`, briefID).Scan(&goalType, &goal, &text), ShouldBeNil)
			So(goalType, ShouldEqual, "check_partner")
			So(goal, ShouldEqual, "check my partner honestly")
			So(text, ShouldEqual, strings.Repeat("n", 500))
		})

		Convey("Another user cannot update the brief", func() {
			err := f.svc.UpdateContextBrief(ctx, consultationsdomain.UpdateBriefContextRequest{
				BriefID: briefID, UserID: stranger, GoalType: consultationsdomain.CheckPartnerBriefGoal,
				Goal: "check my partner honestly", Context: strings.Repeat("n", 500),
			})

			So(errors.Is(err, consultationsdomain.ErrBriefNotFound), ShouldBeTrue)
		})

		Convey("An admin adds notes and the action is audited in the same transaction", func() {
			err := f.svc.AddNotesToBrief(ctx, consultationsdomain.AddBriefNotesRequest{
				BriefID: briefID, AdminUserID: f.adminID, ReviewNotes: "  ask about the history  ",
			})
			So(err, ShouldBeNil)

			var notes string
			So(f.pool.QueryRow(ctx, `SELECT review_notes FROM consultation_briefs WHERE id = $1`, briefID).Scan(&notes), ShouldBeNil)
			So(notes, ShouldEqual, "ask about the history")

			var actionType, targetType, adminID string
			So(f.pool.QueryRow(ctx, `SELECT action_type, target_type, admin_user_id FROM admin_actions WHERE target_id = $1`, briefID).
				Scan(&actionType, &targetType, &adminID), ShouldBeNil)
			So(actionType, ShouldEqual, string(auditdomain.ActionAddNotes))
			So(targetType, ShouldEqual, string(auditdomain.TargetBrief))
			So(adminID, ShouldEqual, f.adminID)
		})

		Convey("Notes on an unknown brief are refused and not audited", func() {
			err := f.svc.AddNotesToBrief(ctx, consultationsdomain.AddBriefNotesRequest{
				BriefID: unknownUUID, AdminUserID: f.adminID, ReviewNotes: "x",
			})

			So(errors.Is(err, consultationsdomain.ErrBriefNotFound), ShouldBeTrue)
			So(testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM admin_actions WHERE target_id = $1`, unknownUUID), ShouldEqual, 0)
		})
	})
}
