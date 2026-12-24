package consultationsrepository

import (
	"context"
	"strconv"
	"testing"
	"time"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

var (
	rangeFrom = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	rangeTo   = time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC)
)

func countRow(total int) *testutil.MockRow {
	return &testutil.MockRow{ScanFn: func(dest ...any) error {
		*testutil.CastInt(dest[0], 0) = total
		return nil
	}}
}

func fakeConsultant(n int) *consultationsdomain.User {
	id := strconv.Itoa(n)

	return &consultationsdomain.User{ID: "consultant-" + id, FirstName: "Anna" + id, LastName: "K", AvatarURL: "u", Bio: "b"}
}

func fakeConsultantScan(c *consultationsdomain.User) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[0], 0) = c.ID
		*testutil.CastStr(dest[1], 1) = c.FirstName
		*testutil.CastStr(dest[2], 2) = c.LastName
		*testutil.CastStr(dest[3], 3) = c.AvatarURL
		*testutil.CastStr(dest[4], 4) = c.Bio

		return nil
	}
}

// fakeUserScan simulates row.Scan for getUserByIDSQL: the consultant columns plus the email.
func fakeUserScan(u *consultationsdomain.User) func(dest ...any) error {
	consultantScan := fakeConsultantScan(u)
	return func(dest ...any) error {
		if err := consultantScan(dest...); err != nil {
			return err
		}
		*testutil.CastStr(dest[5], 5) = u.Email
		*testutil.CastBool(dest[6], 6) = u.Active
		*testutil.CastBool(dest[7], 7) = u.Admin

		return nil
	}
}

func fakeAdminSlotScanNoBooking(slot *consultationsdomain.Slot) func(dest ...any) error {
	return fakeAdminSlotScan(slot, nil, nil)
}

func TestGetAvailableSlots(t *testing.T) {
	testutil.TestCountListMethod(t, "GetAvailableSlots",
		func(runner *testutil.MockQueryRunner) func(context.Context, pagination.Params) ([]*consultationsdomain.PublicSlot, int, error) {
			return func(ctx context.Context, _ pagination.Params) ([]*consultationsdomain.PublicSlot, int, error) {
				return newTestRepo(runner).GetAvailableSlots(ctx, rangeFrom, rangeTo, rangeFrom, nil)
			}
		}, fakePublicSlot, fakePublicSlotScan)
}

func TestGetAvailableSlotsQueryArgs(t *testing.T) {
	Convey("Given a consultations repository", t, func() {
		var gotQuery string
		var gotArgs []any
		repo := newTestRepo(&testutil.MockQueryRunner{
			QueryRowFn: func(_ context.Context, _ string, _ ...any) pgx.Row { return countRow(2) },
			QueryFn: func(_ context.Context, query string, args ...any) (pgx.Rows, error) {
				gotQuery, gotArgs = query, args
				return &testutil.MockRows{Rows: []*testutil.MockRow{
					{ScanFn: fakePublicSlotScan(fakePublicSlot(1))},
					{ScanFn: fakePublicSlotScan(fakePublicSlot(2))},
				}}, nil
			},
		})

		Convey("When no consultant is given, the range and a nil consultant are passed and only available slots are queried", func() {
			got, total, err := repo.GetAvailableSlots(context.Background(), rangeFrom, rangeTo, rangeFrom, nil)

			So(err, ShouldBeNil)
			So(total, ShouldEqual, 2)
			So(got, ShouldResemble, []*consultationsdomain.PublicSlot{fakePublicSlot(1), fakePublicSlot(2)})
			So(gotArgs, ShouldResemble, []any{rangeFrom, rangeTo, (*string)(nil), rangeFrom})
			So(gotQuery, ShouldContainSubstring, "status = 'available'")
		})

		Convey("When a consultant is given, it is passed as the third arg", func() {
			consultantID := "consultant-1"

			_, _, err := repo.GetAvailableSlots(context.Background(), rangeFrom, rangeTo, rangeFrom, &consultantID)

			So(err, ShouldBeNil)
			So(gotArgs, ShouldResemble, []any{rangeFrom, rangeTo, &consultantID, rangeFrom})
		})
	})
}

func TestGetAllSlots(t *testing.T) {
	testutil.TestCountListMethod(t, "GetAllSlots",
		func(runner *testutil.MockQueryRunner) func(context.Context, pagination.Params) ([]*consultationsdomain.Slot, int, error) {
			return func(ctx context.Context, _ pagination.Params) ([]*consultationsdomain.Slot, int, error) {
				return newTestRepo(runner).GetAllSlots(ctx, rangeFrom, rangeTo, nil)
			}
		}, fakeSlot, fakeAdminSlotScanNoBooking)
}

func TestGetAllSlotsBooking(t *testing.T) {
	Convey("Given a consultations repository", t, func() {
		var gotArgs []any
		free, booked := fakeSlot(1), fakeSlot(2)
		booked.Status = consultationsdomain.SlotStatusBooked
		briefID, userID := "brief-1", "user-1"
		repo := newTestRepo(&testutil.MockQueryRunner{
			QueryRowFn: func(_ context.Context, _ string, _ ...any) pgx.Row { return countRow(2) },
			QueryFn: func(_ context.Context, _ string, args ...any) (pgx.Rows, error) {
				gotArgs = args
				return &testutil.MockRows{Rows: []*testutil.MockRow{
					{ScanFn: fakeAdminSlotScan(free, nil, nil)},
					{ScanFn: fakeAdminSlotScan(booked, &briefID, &userID)},
				}}, nil
			},
		})

		Convey("When a booked slot has a holder, the booking is set; a free slot has none", func() {
			got, total, err := repo.GetAllSlots(context.Background(), rangeFrom, rangeTo, nil)

			So(err, ShouldBeNil)
			So(total, ShouldEqual, 2)
			So(got, ShouldHaveLength, 2)
			So(got[0].Booking, ShouldBeNil)
			So(got[1].Booking, ShouldResemble, &consultationsdomain.SlotBooking{BriefID: "brief-1", UserID: "user-1"})
			So(gotArgs, ShouldResemble, []any{rangeFrom, rangeTo, (*string)(nil)})
		})
	})
}

func TestGetSlotsByIDsForUpdate(t *testing.T) {
	ids := []string{"slot-1", "slot-2"}

	testutil.TestListMethod(t, "GetSlotsByIDsForUpdate",
		func(runner *testutil.MockQueryRunner) func(context.Context, pagination.Params) ([]*consultationsdomain.Slot, error) {
			return func(ctx context.Context, _ pagination.Params) ([]*consultationsdomain.Slot, error) {
				return newTestRepo(runner).GetSlotsByIDsForUpdate(ctx, ids)
			}
		}, fakeSlot, fakeSlotScan)

	Convey("Given a consultations repository", t, func() {
		var gotQuery string
		var gotArgs []any
		repo := newTestRepo(&testutil.MockQueryRunner{
			QueryFn: func(_ context.Context, query string, args ...any) (pgx.Rows, error) {
				gotQuery, gotArgs = query, args
				return &testutil.MockRows{}, nil
			},
		})

		Convey("When slots are requested, ids are passed as one array arg and the rows are locked", func() {
			_, err := repo.GetSlotsByIDsForUpdate(context.Background(), ids)

			So(err, ShouldBeNil)
			So(gotArgs, ShouldResemble, []any{ids})
			So(gotQuery, ShouldContainSubstring, "FOR UPDATE")
		})
	})
}

func TestUpdateSlotsStatus(t *testing.T) {
	Convey("Given a consultations repository", t, func() {
		var execErr error
		var affected int64
		var execCalls int
		var gotQuery string
		var gotArgs []any
		repo := newTestRepo(&testutil.MockQueryRunner{
			ExecFn: func(_ context.Context, query string, args ...any) (pgconn.CommandTag, error) {
				execCalls++
				gotQuery, gotArgs = query, args
				if execErr != nil {
					return pgconn.CommandTag{}, execErr
				}
				return pgconn.NewCommandTag("UPDATE " + strconv.FormatInt(affected, 10)), nil
			},
		})
		ids := []string{"slot-1", "slot-2"}

		Convey("When there is nothing to update, no statement runs", func() {
			err := repo.UpdateSlotsStatus(context.Background(), nil, consultationsdomain.SlotStatusBlocked, "admin-1")

			So(err, ShouldBeNil)
			So(execCalls, ShouldEqual, 0)
		})

		Convey("When every slot is updated, status, admin and ids are passed in order and booked slots are guarded", func() {
			affected = 2

			err := repo.UpdateSlotsStatus(context.Background(), ids, consultationsdomain.SlotStatusBlocked, "admin-1")

			So(err, ShouldBeNil)
			So(gotArgs, ShouldResemble, []any{consultationsdomain.SlotStatusBlocked, "admin-1", ids})
			So(gotQuery, ShouldContainSubstring, "status <> 'booked'")
		})

		Convey("When fewer rows changed than ids given", func() {
			affected = 1

			err := repo.UpdateSlotsStatus(context.Background(), ids, consultationsdomain.SlotStatusAvailable, "admin-1")

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "updated 1 of 2")
		})

		Convey("When the statement fails", func() {
			execErr = testutil.ErrDBUnexpected

			err := repo.UpdateSlotsStatus(context.Background(), ids, consultationsdomain.SlotStatusBlocked, "admin-1")

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "repository.UpdateSlotsStatus")
		})
	})
}

func TestCreateSlotsIfMissing(t *testing.T) {
	Convey("Given a consultations repository", t, func() {
		var execErr error
		var execCalls int
		var gotArgs []any
		repo := newTestRepo(&testutil.MockQueryRunner{
			ExecFn: func(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
				execCalls++
				gotArgs = args
				if execErr != nil {
					return pgconn.CommandTag{}, execErr
				}
				return pgconn.NewCommandTag("INSERT 0 3"), nil
			},
		})
		dates := []time.Time{rangeFrom, rangeFrom, rangeTo}
		starts := []string{"09:00", "11:00", "09:00"}

		Convey("When there is nothing to create, no statement runs", func() {
			err := repo.CreateSlotsIfMissing(context.Background(), "consultant-1", nil, nil, 120)

			So(err, ShouldBeNil)
			So(execCalls, ShouldEqual, 0)
		})

		Convey("When dates and start times differ in length", func() {
			err := repo.CreateSlotsIfMissing(context.Background(), "consultant-1", dates, starts[:2], 120)

			So(err, ShouldNotBeNil)
			So(execCalls, ShouldEqual, 0)
		})

		Convey("When slots are inserted, args are passed in order", func() {
			err := repo.CreateSlotsIfMissing(context.Background(), "consultant-1", dates, starts, 120)

			So(err, ShouldBeNil)
			So(gotArgs, ShouldResemble, []any{"consultant-1", dates, starts, 120})
		})

		Convey("When the statement fails", func() {
			execErr = testutil.ErrDBUnexpected

			err := repo.CreateSlotsIfMissing(context.Background(), "consultant-1", dates, starts, 120)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "repository.CreateSlotsIfMissing")
		})
	})
}

func TestGetConsultants(t *testing.T) {
	testutil.TestListMethod(t, "GetConsultants",
		func(runner *testutil.MockQueryRunner) func(context.Context, pagination.Params) ([]*consultationsdomain.User, error) {
			return func(ctx context.Context, _ pagination.Params) ([]*consultationsdomain.User, error) {
				return newTestRepo(runner).GetConsultants(ctx)
			}
		}, fakeConsultant, fakeConsultantScan)

	Convey("Given a consultations repository", t, func() {
		var gotQuery string
		repo := newTestRepo(&testutil.MockQueryRunner{
			QueryFn: func(_ context.Context, query string, _ ...any) (pgx.Rows, error) {
				gotQuery = query
				return &testutil.MockRows{}, nil
			},
		})

		Convey("When consultants are requested, only live active admins are queried", func() {
			_, err := repo.GetConsultants(context.Background())

			So(err, ShouldBeNil)
			So(gotQuery, ShouldContainSubstring, "role = 'admin'")
			So(gotQuery, ShouldContainSubstring, "status = 'active'")
			So(gotQuery, ShouldContainSubstring, "deleted_at IS NULL")
		})
	})
}
