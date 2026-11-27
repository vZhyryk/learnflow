//go:build integration

package worker

import (
	"context"
	"testing"

	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

type notificationKinder interface {
	notificationKind() string
}

// recordNotification only logs a rejected insert, so a kind missing from notifications_kind_check would drop every
// record silently; this checks each registered worker's kind against the real CHECK.
func TestEmailWorkersNotificationKinds_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given every email worker registered in NewEmailWorkers", t, func() {
		var kinds []string
		for _, w := range NewEmailWorkers(nil, nil, testutil.NewTestLogger(), nil, "https://example.com") {
			k, ok := w.(notificationKinder)
			So(ok, ShouldBeTrue)
			if kind := k.notificationKind(); kind != "" {
				kinds = append(kinds, kind)
			}
		}

		Convey("The booking workers record notifications", func() {
			So(kinds, ShouldHaveLength, 7)
			So(kinds, ShouldContain, "consultation_booked_admin")
			So(kinds, ShouldContain, "booking_created")
			So(kinds, ShouldContain, "booking_rescheduled")
			So(kinds, ShouldContain, "booking_cancelled")
		})

		Convey("Every kind they record is accepted by notifications_kind_check", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				userID := testutil.InsertRandomTestUser(t, tx)

				for _, kind := range kinds {
					_, err := tx.Exec(ctx, insertEmailNotificationSQL, userID, kind, deliverySent, `{}`, nil)
					So(err, ShouldBeNil)
				}
			})
		})
	})
}
