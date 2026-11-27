//go:build integration

package consultationsrepository

import (
	"context"
	"errors"
	"testing"
	"time"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

// newStoredBooking stores a slot, a brief and a booking for userID and returns the booking.
func newStoredBooking(ctx context.Context, t *testing.T, repo *Repository, tx pgx.Tx, userID, consultantID, date string) *consultationsdomain.Booking {
	slotID := testutil.InsertTestConsultationSlot(t, tx, consultantID, date, "09:00", "booked")
	brief, err := repo.CreateBrief(ctx, newBrief(userID, slotID))
	So(err, ShouldBeNil)

	scheduledAt := day(date).Add(9 * time.Hour)
	booking, err := repo.CreateBooking(ctx, &consultationsdomain.Booking{
		BriefID: brief.ID, UserID: userID, SlotID: slotID, ScheduledAt: scheduledAt,
	})
	So(err, ShouldBeNil)

	return booking
}

func bookingStatus(ctx context.Context, tx pgx.Tx, id string) (status string, handledBy *string) {
	So(tx.QueryRow(ctx, `SELECT status, handled_by_user_id FROM consultation_bookings WHERE id = $1`, id).Scan(&status, &handledBy), ShouldBeNil)

	return status, handledBy
}

func isBriefNotFound(err error) bool {
	return errors.Is(err, consultationsdomain.ErrBriefNotFound)
}

func isInvalidState(err error) bool {
	return errors.Is(err, consultationsdomain.ErrBookingInvalidState)
}

func isNotFound(err error) bool {
	return errors.Is(err, consultationsdomain.ErrBookingNotFound)
}

func TestConfirmAndComplete_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a stored booking in real Postgres", t, func() {
		Convey("ConfirmBooking confirms a created booking once and records the admin", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				adminID := testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantID, "2031-05-01")

				So(repo.ConfirmBooking(ctx, booking.ID, adminID), ShouldBeNil)

				status, handledBy := bookingStatus(ctx, tx, booking.ID)
				So(status, ShouldEqual, "confirmed")
				So(handledBy, ShouldNotBeNil)
				So(*handledBy, ShouldEqual, adminID)
				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM consultation_bookings WHERE id = $1 AND confirmed_at IS NOT NULL`, booking.ID), ShouldEqual, 1)

				So(isInvalidState(repo.ConfirmBooking(ctx, booking.ID, adminID)), ShouldBeTrue)
				So(isInvalidState(repo.ConfirmBooking(ctx, unknownUUID, adminID)), ShouldBeTrue)
			})
		})

		Convey("CompleteBooking completes only a confirmed booking, and only for the admin who confirmed it", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				confirmer := testutil.InsertRandomTestUser(t, tx)
				other := testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantID, "2031-05-01")

				So(isInvalidState(repo.CompleteBooking(ctx, booking.ID, confirmer)), ShouldBeTrue)

				So(repo.ConfirmBooking(ctx, booking.ID, confirmer), ShouldBeNil)
				So(isInvalidState(repo.CompleteBooking(ctx, booking.ID, other)), ShouldBeTrue)

				So(repo.CompleteBooking(ctx, booking.ID, confirmer), ShouldBeNil)
				status, _ := bookingStatus(ctx, tx, booking.ID)
				So(status, ShouldEqual, "completed")
				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM consultation_bookings WHERE id = $1 AND completed_at IS NOT NULL`, booking.ID), ShouldEqual, 1)

				So(isInvalidState(repo.CompleteBooking(ctx, booking.ID, confirmer)), ShouldBeTrue)
			})
		})

		Convey("SetNoShowBooking marks only a confirmed booking, and only for the admin who confirmed it", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				confirmer := testutil.InsertRandomTestUser(t, tx)
				other := testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantID, "2031-05-01")

				So(isInvalidState(repo.SetNoShowBooking(ctx, booking.ID, confirmer)), ShouldBeTrue)

				So(repo.ConfirmBooking(ctx, booking.ID, confirmer), ShouldBeNil)
				So(isInvalidState(repo.SetNoShowBooking(ctx, booking.ID, other)), ShouldBeTrue)

				So(repo.SetNoShowBooking(ctx, booking.ID, confirmer), ShouldBeNil)
				status, _ := bookingStatus(ctx, tx, booking.ID)
				So(status, ShouldEqual, "no_show")
				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM consultation_bookings WHERE id = $1 AND completed_at IS NOT NULL`, booking.ID), ShouldEqual, 1)

				So(isInvalidState(repo.SetNoShowBooking(ctx, booking.ID, confirmer)), ShouldBeTrue)
			})
		})
	})
}

func TestCancelByUser_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a stored booking in real Postgres", t, func() {
		Convey("CancelBookingByUser cancels only the owner's live booking", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				owner := testutil.InsertRandomTestUser(t, tx)
				stranger := testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, owner, consultantID, "2031-05-01")

				So(isInvalidState(repo.CancelBookingByUser(ctx, booking.ID, stranger)), ShouldBeTrue)
				status, _ := bookingStatus(ctx, tx, booking.ID)
				So(status, ShouldEqual, "created")

				So(repo.CancelBookingByUser(ctx, booking.ID, owner), ShouldBeNil)
				status, _ = bookingStatus(ctx, tx, booking.ID)
				So(status, ShouldEqual, "cancelled")
				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM consultation_bookings WHERE id = $1 AND cancelled_at IS NOT NULL`, booking.ID), ShouldEqual, 1)

				So(isInvalidState(repo.CancelBookingByUser(ctx, booking.ID, owner)), ShouldBeTrue)
			})
		})

		Convey("CancelBookingByUser also cancels a confirmed booking but never a completed one", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				owner := testutil.InsertRandomTestUser(t, tx)
				adminID := testutil.InsertRandomTestUser(t, tx)
				confirmed := newStoredBooking(ctx, t, repo, tx, owner, consultantID, "2031-05-01")
				completed := newStoredBooking(ctx, t, repo, tx, owner, consultantID, "2031-05-02")
				So(repo.ConfirmBooking(ctx, confirmed.ID, adminID), ShouldBeNil)
				So(repo.ConfirmBooking(ctx, completed.ID, adminID), ShouldBeNil)
				So(repo.CompleteBooking(ctx, completed.ID, adminID), ShouldBeNil)

				So(repo.CancelBookingByUser(ctx, confirmed.ID, owner), ShouldBeNil)
				So(isInvalidState(repo.CancelBookingByUser(ctx, completed.ID, owner)), ShouldBeTrue)
			})
		})
	})
}

func TestCancelByAdmin_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given stored bookings in real Postgres", t, func() {
		Convey("The slot consultant cancels a booking nobody has confirmed and becomes its handler; another admin cannot", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				otherAdmin := testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantID, "2031-05-01")

				So(isInvalidState(repo.CancelBookingByAdmin(ctx, booking.ID, otherAdmin)), ShouldBeTrue)
				So(repo.CancelBookingByAdmin(ctx, booking.ID, consultantID), ShouldBeNil)

				status, handledBy := bookingStatus(ctx, tx, booking.ID)
				So(status, ShouldEqual, "cancelled")
				So(handledBy, ShouldNotBeNil)
				So(*handledBy, ShouldEqual, consultantID)
				So(isInvalidState(repo.CancelBookingByAdmin(ctx, booking.ID, consultantID)), ShouldBeTrue)
			})
		})

		Convey("A confirmed booking can be cancelled only by the slot consultant who confirmed it", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				confirmer := testutil.InsertRandomTestUser(t, tx)
				other := testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), confirmer, "2031-05-01")
				So(repo.ConfirmBooking(ctx, booking.ID, confirmer), ShouldBeNil)

				So(isInvalidState(repo.CancelBookingByAdmin(ctx, booking.ID, other)), ShouldBeTrue)
				status, _ := bookingStatus(ctx, tx, booking.ID)
				So(status, ShouldEqual, "confirmed")

				So(repo.CancelBookingByAdmin(ctx, booking.ID, confirmer), ShouldBeNil)
			})
		})

		Convey("A completed or unknown booking cannot be cancelled", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				adminID := testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantID, "2031-05-01")
				So(repo.ConfirmBooking(ctx, booking.ID, adminID), ShouldBeNil)
				So(repo.CompleteBooking(ctx, booking.ID, adminID), ShouldBeNil)

				So(isInvalidState(repo.CancelBookingByAdmin(ctx, booking.ID, adminID)), ShouldBeTrue)
				So(isInvalidState(repo.CancelBookingByAdmin(ctx, unknownUUID, adminID)), ShouldBeTrue)
			})
		})
	})
}

func TestBookingReads_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a stored booking in real Postgres", t, func() {
		Convey("GetBookingByIDByUser finds the owner's booking only", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				owner := testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, owner, consultantID, "2031-05-01")

				got, err := repo.GetBookingByIDByUser(ctx, booking.ID, owner)
				So(err, ShouldBeNil)
				So(got.ID, ShouldEqual, booking.ID)
				So(got.UserID, ShouldEqual, owner)
				So(got.Status, ShouldEqual, consultationsdomain.CreatedBookingStatus)

				_, err = repo.GetBookingByIDByUser(ctx, booking.ID, testutil.InsertRandomTestUser(t, tx))
				So(isNotFound(err), ShouldBeTrue)
			})
		})

		Convey("GetBookingByIDByAdmin finds a booking only for the consultant of its slot", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantID, "2031-05-01")

				got, err := repo.GetBookingByIDByAdmin(ctx, booking.ID, consultantID)
				So(err, ShouldBeNil)
				So(got.ID, ShouldEqual, booking.ID)

				_, err = repo.GetBookingByIDByAdmin(ctx, booking.ID, testutil.InsertRandomTestUser(t, tx))
				So(isNotFound(err), ShouldBeTrue)

				_, err = repo.GetBookingByIDByAdmin(ctx, unknownUUID, consultantID)
				So(isNotFound(err), ShouldBeTrue)
			})
		})

		Convey("AddNotesToBooking stores the notes, and ErrBookingNotFound for an unknown booking", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantID, "2031-05-01")

				So(repo.AddNotesToBooking(ctx, "call at noon", booking.ID), ShouldBeNil)

				var notes *string
				So(tx.QueryRow(ctx, `SELECT notes FROM consultation_bookings WHERE id = $1`, booking.ID).Scan(&notes), ShouldBeNil)
				So(notes, ShouldNotBeNil)
				So(*notes, ShouldEqual, "call at noon")

				So(isNotFound(repo.AddNotesToBooking(ctx, "x", unknownUUID)), ShouldBeTrue)
			})
		})
	})
}

func TestUpdateBookingSlot_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a stored booking in real Postgres", t, func() {
		Convey("UpdateBookingSlot moves a live booking, and refuses a cancelled or unknown one", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				owner := testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, owner, consultantID, "2031-05-01")
				newSlot := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-02", "11:00", "booked")
				newTime := time.Date(2031, 5, 2, 11, 0, 0, 0, time.UTC)

				So(repo.UpdateBookingSlot(ctx, booking.ID, newSlot, newTime), ShouldBeNil)

				var slotID string
				var scheduledAt time.Time
				So(tx.QueryRow(ctx, `SELECT slot_id, scheduled_at FROM consultation_bookings WHERE id = $1`, booking.ID).Scan(&slotID, &scheduledAt), ShouldBeNil)
				So(slotID, ShouldEqual, newSlot)
				So(scheduledAt.Equal(newTime), ShouldBeTrue)

				So(isNotFound(repo.UpdateBookingSlot(ctx, unknownUUID, newSlot, newTime)), ShouldBeTrue)

				So(repo.CancelBookingByUser(ctx, booking.ID, owner), ShouldBeNil)
				So(isNotFound(repo.UpdateBookingSlot(ctx, booking.ID, newSlot, newTime)), ShouldBeTrue)
			})
		})

		Convey("UpdateSlotBrief moves only the given brief, not other briefs of the user on the same slot", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				owner := testutil.InsertRandomTestUser(t, tx)
				stranger := testutil.InsertRandomTestUser(t, tx)
				oldSlot := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "booked")
				newSlot := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-02", "09:00", "booked")
				cancelledBefore, err := repo.CreateBrief(ctx, newBrief(owner, oldSlot))
				So(err, ShouldBeNil)
				current, err := repo.CreateBrief(ctx, newBrief(owner, oldSlot))
				So(err, ShouldBeNil)

				So(isBriefNotFound(repo.UpdateSlotBrief(ctx, current.ID, stranger, newSlot)), ShouldBeTrue)
				So(repo.UpdateSlotBrief(ctx, current.ID, owner, newSlot), ShouldBeNil)

				slotOf := func(id string) string {
					var slotID string
					So(tx.QueryRow(ctx, `SELECT slot_id FROM consultation_briefs WHERE id = $1`, id).Scan(&slotID), ShouldBeNil)

					return slotID
				}
				So(slotOf(current.ID), ShouldEqual, newSlot)
				So(slotOf(cancelledBefore.ID), ShouldEqual, oldSlot)
				So(isBriefNotFound(repo.UpdateSlotBrief(ctx, unknownUUID, owner, newSlot)), ShouldBeTrue)
			})
		})

		Convey("FreeSlot makes a booked slot available again and refuses one that is not booked", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				adminID := testutil.InsertRandomTestUser(t, tx)
				booked := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "09:00", "booked")
				free := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-01", "11:00", "available")

				freed, err := repo.FreeSlot(ctx, booked, adminID)
				So(err, ShouldBeNil)
				So(freed.ID, ShouldEqual, booked)

				var status string
				So(tx.QueryRow(ctx, `SELECT status FROM consultation_slots WHERE id = $1`, booked).Scan(&status), ShouldBeNil)
				So(status, ShouldEqual, "available")

				_, err = repo.FreeSlot(ctx, free, adminID)
				So(errors.Is(err, consultationsdomain.ErrSlotNotAvailable), ShouldBeTrue)
			})
		})
	})
}

func TestGetUserBookings_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given bookings of several users in real Postgres", t, func() {
		Convey("GetUserBookings returns only the user's bookings, newest slot first, with the consultant's data", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				_, err := tx.Exec(ctx, `INSERT INTO user_profiles (user_id, first_name, last_name) VALUES ($1, 'Ada', 'Lovelace')`, consultantID)
				So(err, ShouldBeNil)
				userID := testutil.InsertRandomTestUser(t, tx)
				older := newStoredBooking(ctx, t, repo, tx, userID, consultantID, "2031-05-01")
				newer := newStoredBooking(ctx, t, repo, tx, userID, consultantID, "2031-05-03")
				newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantID, "2031-05-07")

				got, total, err := repo.GetUserBookings(ctx, userID, pagination.NewParams(1, 10))

				So(err, ShouldBeNil)
				So(total, ShouldEqual, 2)
				So(got, ShouldHaveLength, 2)
				So(got[0].ID, ShouldEqual, newer.ID)
				So(got[1].ID, ShouldEqual, older.ID)
				So(got[0].ConsultantFirstName, ShouldEqual, "Ada")
				So(got[0].ConsultantLastName, ShouldEqual, "Lovelace")
				So(got[0].ConsultantEmail, ShouldNotBeEmpty)
				So(got[0].StartTime, ShouldEqual, "09:00")
				So(got[0].GoalType, ShouldEqual, consultationsdomain.AnalyzeSituationBriefGoal)
			})
		})

		Convey("GetUserBookings pages the list", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				newStoredBooking(ctx, t, repo, tx, userID, consultantID, "2031-05-01")
				second := newStoredBooking(ctx, t, repo, tx, userID, consultantID, "2031-05-02")
				newStoredBooking(ctx, t, repo, tx, userID, consultantID, "2031-05-03")

				got, total, err := repo.GetUserBookings(ctx, userID, pagination.NewParams(2, 1))

				So(err, ShouldBeNil)
				So(total, ShouldEqual, 3)
				So(got, ShouldHaveLength, 1)
				So(got[0].ID, ShouldEqual, second.ID)
			})
		})
	})
}

// The admin list is global and other packages commit bookings to the same database at the same time, so these
// tests narrow by the random admin ids where they can and otherwise assert on what is present, not on exact sets.
func TestGetAdminBookings_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given bookings in several states in real Postgres", t, func() {
		Convey("Without filters every booking is listed with the client's data", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				clientID := testutil.InsertRandomTestUser(t, tx)
				_, err := tx.Exec(ctx, `INSERT INTO user_profiles (user_id, first_name, last_name) VALUES ($1, 'Grace', 'Hopper')`, clientID)
				So(err, ShouldBeNil)
				first := newStoredBooking(ctx, t, repo, tx, clientID, consultantID, "2031-05-01")
				second := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantID, "2031-05-02")
				So(repo.AddNotesToBooking(ctx, "booking note", first.ID), ShouldBeNil)
				So(repo.AddNotesToBrief(ctx, "brief note", first.BriefID, consultantID), ShouldBeNil)

				got, total, err := repo.GetAdminBookings(ctx, consultationsdomain.GetAdminBookingFilters{ConsultantID: &consultantID}, pagination.NewParams(1, 50))

				So(err, ShouldBeNil)
				So(total, ShouldEqual, 2)
				byID := map[string]*consultationsdomain.AdminBooking{}
				for _, b := range got {
					byID[b.ID] = b
				}
				So(byID, ShouldContainKey, second.ID)
				row := byID[first.ID]
				So(row, ShouldNotBeNil)
				So(row.UserFirstName, ShouldEqual, "Grace")
				So(row.UserLastName, ShouldEqual, "Hopper")
				So(row.UserEmail, ShouldNotBeEmpty)
				So(row.BookingNotes, ShouldEqual, "booking note")
				So(row.BriefNotes, ShouldEqual, "brief note")
			})
		})
	})
}

func TestGetAdminBookingsAllConsultants_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given bookings of two consultants in real Postgres", t, func() {
		Convey("Without a consultant both are listed, and a consultant id narrows the list to that consultant", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantA := testutil.InsertRandomTestUser(t, tx)
				consultantB := testutil.InsertRandomTestUser(t, tx)
				// Far-future dates put these rows first in the date-descending list, ahead of other packages' data.
				ofA := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantA, "2099-12-30")
				ofB := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantB, "2099-12-31")

				all, total, err := repo.GetAdminBookings(ctx, consultationsdomain.GetAdminBookingFilters{}, pagination.NewParams(1, 50))
				So(err, ShouldBeNil)
				So(total, ShouldBeGreaterThanOrEqualTo, 2)
				ids := map[string]bool{}
				for _, b := range all {
					ids[b.ID] = true
				}
				So(ids[ofA.ID], ShouldBeTrue)
				So(ids[ofB.ID], ShouldBeTrue)

				onlyB, totalB, err := repo.GetAdminBookings(ctx, consultationsdomain.GetAdminBookingFilters{ConsultantID: &consultantB}, pagination.NewParams(1, 50))
				So(err, ShouldBeNil)
				So(totalB, ShouldEqual, 1)
				So(onlyB, ShouldHaveLength, 1)
				So(onlyB[0].ID, ShouldEqual, ofB.ID)
			})
		})
	})
}

func TestGetAdminBookingsFilters_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given bookings in several states in real Postgres", t, func() {
		Convey("The consultant and state filters narrow the list", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantA := testutil.InsertRandomTestUser(t, tx)
				consultantB := testutil.InsertRandomTestUser(t, tx)
				adminID := testutil.InsertRandomTestUser(t, tx)
				created := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantA, "2031-05-01")
				confirmed := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantA, "2031-05-02")
				cancelled := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantB, "2031-05-03")
				So(repo.ConfirmBooking(ctx, confirmed.ID, adminID), ShouldBeNil)
				So(repo.CancelBookingByAdmin(ctx, cancelled.ID, consultantB), ShouldBeNil)
				yes, no := true, false

				ids := func(filters consultationsdomain.GetAdminBookingFilters) []string {
					got, _, err := repo.GetAdminBookings(ctx, filters, pagination.NewParams(1, 50))
					So(err, ShouldBeNil)
					out := make([]string, 0, len(got))
					for _, b := range got {
						out = append(out, b.ID)
					}

					return out
				}

				So(ids(consultationsdomain.GetAdminBookingFilters{ConsultantID: &consultantA}), ShouldResemble, []string{confirmed.ID, created.ID})
				So(ids(consultationsdomain.GetAdminBookingFilters{ConsultantID: &consultantB}), ShouldResemble, []string{cancelled.ID})
				So(ids(consultationsdomain.GetAdminBookingFilters{ConsultantID: &consultantA, IsConfirmedFilterAdded: &yes}), ShouldResemble, []string{confirmed.ID})
				So(ids(consultationsdomain.GetAdminBookingFilters{ConsultantID: &consultantA, IsConfirmedFilterAdded: &no}), ShouldResemble, []string{created.ID})
				So(ids(consultationsdomain.GetAdminBookingFilters{ConsultantID: &consultantB, IsCanceledFilterAdded: &yes}), ShouldResemble, []string{cancelled.ID})
				So(ids(consultationsdomain.GetAdminBookingFilters{ConsultantID: &consultantB, IsCompletedFilterAdded: &yes}), ShouldBeEmpty)

				So(ids(consultationsdomain.GetAdminBookingFilters{ConsultantID: &consultantA, IsConfirmedFilterAdded: &no, IsCanceledFilterAdded: &no}), ShouldResemble, []string{created.ID})
				So(ids(consultationsdomain.GetAdminBookingFilters{ConsultantID: &consultantB, IsConfirmedFilterAdded: &no, IsCanceledFilterAdded: &no}), ShouldBeEmpty)
			})
		})
	})
}

func TestGetAdminBookingsCompletedFilter_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a completed and a no_show booking in real Postgres", t, func() {
		Convey("The completed filter separates them, though both have completed_at", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				noShow := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantID, "2031-05-01")
				completed := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantID, "2031-05-02")
				for _, id := range []string{noShow.ID, completed.ID} {
					So(repo.ConfirmBooking(ctx, id, consultantID), ShouldBeNil)
				}
				So(repo.SetNoShowBooking(ctx, noShow.ID, consultantID), ShouldBeNil)
				So(repo.CompleteBooking(ctx, completed.ID, consultantID), ShouldBeNil)
				yes, no := true, false

				ids := func(filters consultationsdomain.GetAdminBookingFilters) []string {
					got, _, err := repo.GetAdminBookings(ctx, filters, pagination.NewParams(1, 50))
					So(err, ShouldBeNil)
					out := make([]string, 0, len(got))
					for _, b := range got {
						out = append(out, b.ID)
					}

					return out
				}

				So(ids(consultationsdomain.GetAdminBookingFilters{ConsultantID: &consultantID, IsCompletedFilterAdded: &yes}), ShouldResemble, []string{completed.ID})
				So(ids(consultationsdomain.GetAdminBookingFilters{ConsultantID: &consultantID, IsCompletedFilterAdded: &no}), ShouldResemble, []string{noShow.ID})
			})
		})
	})
}

func TestUpdateBookingSlotConfirmed_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a confirmed booking in real Postgres", t, func() {
		Convey("UpdateBookingSlot sends a confirmed booking back to created, without confirmation data", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				consultantID := testutil.InsertRandomTestUser(t, tx)
				booking := newStoredBooking(ctx, t, repo, tx, testutil.InsertRandomTestUser(t, tx), consultantID, "2031-05-01")
				So(repo.ConfirmBooking(ctx, booking.ID, consultantID), ShouldBeNil)
				newSlot := testutil.InsertTestConsultationSlot(t, tx, consultantID, "2031-05-02", "11:00", "booked")

				So(repo.UpdateBookingSlot(ctx, booking.ID, newSlot, time.Date(2031, 5, 2, 11, 0, 0, 0, time.UTC)), ShouldBeNil)

				status, handledBy := bookingStatus(ctx, tx, booking.ID)
				So(status, ShouldEqual, "created")
				So(handledBy, ShouldBeNil)
				So(testutil.CountRows(t, tx, `SELECT COUNT(*) FROM consultation_bookings WHERE id = $1 AND confirmed_at IS NULL`, booking.ID), ShouldEqual, 1)
			})
		})
	})
}
