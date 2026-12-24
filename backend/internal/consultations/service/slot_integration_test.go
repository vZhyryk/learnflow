//go:build integration

package consultationsservice

import (
	"context"
	"testing"

	auditdomain "learnflow_backend/internal/audit/domain"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

func TestUpdateSlots_Integration(t *testing.T) {
	Convey("Given committed slots and a real transactor and audit", t, func() {
		f := newCommittedFixture(t)
		ctx := context.Background()
		free := testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, "2041-06-01", "09:00", "available")
		blocked := testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, "2041-06-01", "11:00", "blocked")
		booked := testutil.InsertTestConsultationSlot(t, f.pool, f.consultantID, "2041-06-01", "13:00", "booked")
		t.Cleanup(func() {
			for _, id := range []string{free, blocked, booked} {
				testutil.DeleteAdminActionsByTarget(t, f.pool, id)
			}
		})
		status := func(id string) string {
			var s string
			So(f.pool.QueryRow(ctx, `SELECT status FROM consultation_slots WHERE id = $1`, id).Scan(&s), ShouldBeNil)
			return s
		}
		audited := func(id string) int {
			return testutil.CountRows(t, f.pool, `SELECT COUNT(*) FROM admin_actions WHERE target_id = $1 AND action_type = $2`,
				id, string(auditdomain.ActionUpdateItem))
		}

		Convey("Free and blocked slots swap status and are audited; booked and unknown ones are skipped", func() {
			res, err := f.svc.UpdateSlots(ctx, consultationsdomain.UpdateSlotsRequest{
				AdminUserID: f.adminID,
				Slots: []consultationsdomain.SlotStatusChange{
					{SlotID: free, Status: consultationsdomain.SlotStatusBlocked},
					{SlotID: blocked, Status: consultationsdomain.SlotStatusAvailable},
					{SlotID: booked, Status: consultationsdomain.SlotStatusBlocked},
					{SlotID: unknownUUID, Status: consultationsdomain.SlotStatusBlocked},
				},
			})

			So(err, ShouldBeNil)
			So(res.Applied, ShouldResemble, []string{free, blocked})
			So(res.Skipped, ShouldResemble, []consultationsdomain.SkippedSlot{
				{SlotID: booked, Reason: consultationsdomain.SkipReasonBooked},
				{SlotID: unknownUUID, Reason: consultationsdomain.SkipReasonNotFound},
			})
			So(status(free), ShouldEqual, "blocked")
			So(status(blocked), ShouldEqual, "available")
			So(status(booked), ShouldEqual, "booked")
			So(audited(free), ShouldEqual, 1)
			So(audited(blocked), ShouldEqual, 1)
			So(audited(booked), ShouldEqual, 0)
		})

		Convey("When the audit fails, no slot changes", func() {
			_, err := f.svc.UpdateSlots(ctx, consultationsdomain.UpdateSlotsRequest{
				AdminUserID: unknownUUID,
				Slots:       []consultationsdomain.SlotStatusChange{{SlotID: free, Status: consultationsdomain.SlotStatusBlocked}},
			})

			So(err, ShouldNotBeNil)
			So(status(free), ShouldEqual, "available")
			So(audited(free), ShouldEqual, 0)
		})
	})
}

func TestGenerateSlots_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given an active admin and a service on a test transaction", t, func() {
		Convey("Slots are generated for the consultant, and a second run adds none", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				svc := newIntegrationService(tx)
				consultant := testutil.InsertRandomTestUser(t, tx)
				_, err := tx.Exec(ctx, `UPDATE users SET role = 'admin' WHERE id = $1`, consultant)
				So(err, ShouldBeNil)
				count := func() int {
					var n int
					So(tx.QueryRow(ctx, `SELECT COUNT(*) FROM consultation_slots WHERE consultant_id = $1`, consultant).Scan(&n), ShouldBeNil)
					return n
				}

				So(svc.GenerateSlots(ctx), ShouldBeNil)
				first := count()
				So(first, ShouldBeGreaterThan, 0)

				So(svc.GenerateSlots(ctx), ShouldBeNil)
				So(count(), ShouldEqual, first)
			})
		})

		Convey("A plain user and a blocked admin get no slots", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				svc := newIntegrationService(tx)
				plain := testutil.InsertRandomTestUser(t, tx)
				blocked := testutil.InsertRandomTestUser(t, tx)
				_, err := tx.Exec(ctx, `UPDATE users SET role = 'admin', status = 'blocked' WHERE id = $1`, blocked)
				So(err, ShouldBeNil)

				So(svc.GenerateSlots(ctx), ShouldBeNil)

				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM consultation_slots WHERE consultant_id = ANY($1)`, []string{plain, blocked}), ShouldEqual, 0)
			})
		})
	})
}
