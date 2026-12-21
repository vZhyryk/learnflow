//go:build integration

package activityrepository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	activitydomain "learnflow_backend/internal/activity/domain"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/repository"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

const (
	bookingA = "22222222-2222-2222-2222-222222222221"
	bookingB = "22222222-2222-2222-2222-222222222222"
	bookingC = "22222222-2222-2222-2222-222222222223"
)

func newIntegrationRepo(tx pgx.Tx) *Repository {
	return &Repository{repository.BaseRepository{DB: tx}}
}

// insertAt stores an entry with an explicit created_at, since now() is constant inside one test transaction.
func insertAt(ctx context.Context, tx pgx.Tx, userID, resourceID string, at time.Time) {
	_, err := tx.Exec(ctx,
		`INSERT INTO activity_log (user_id, event_type, resource_type, resource_id, created_at) VALUES ($1, 'create', 'booking', $2, $3)`,
		userID, resourceID, at)
	So(err, ShouldBeNil)
}

func TestInsertLog_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given an activity repository backed by real Postgres", t, func() {
		Convey("An entry is stored with every column and a generated id and timestamp", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				userID := testutil.InsertRandomTestUser(t, tx)

				err := repo.InsertLog(ctx, &userID, "complete", "booking", bookingA, json.RawMessage(`{"note":"ok"}`))
				So(err, ShouldBeNil)

				got, total, err := repo.GetUserActivity(ctx, userID, pagination.NewParams(1, 20))
				So(err, ShouldBeNil)
				So(total, ShouldEqual, 1)
				So(got, ShouldHaveLength, 1)
				So(got[0].ID, ShouldNotBeEmpty)
				So(got[0].UserID, ShouldNotBeNil)
				So(*got[0].UserID, ShouldEqual, userID)
				So(got[0].EventType, ShouldEqual, activitydomain.EventTypeComplete)
				So(got[0].ResourceType, ShouldEqual, activitydomain.ResourceTypeBooking)
				So(got[0].ResourceID, ShouldEqual, bookingA)
				So(string(got[0].MetadataJSON), ShouldContainSubstring, `"note"`)
				So(got[0].CreatedAt.IsZero(), ShouldBeFalse)
			})
		})

		Convey("An entry without metadata stores SQL NULL", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				userID := testutil.InsertRandomTestUser(t, tx)

				So(repo.InsertLog(ctx, &userID, "create", "booking", bookingA, nil), ShouldBeNil)

				var isNull bool
				So(tx.QueryRow(ctx, `SELECT metadata_json IS NULL FROM activity_log WHERE user_id = $1`, userID).Scan(&isNull), ShouldBeNil)
				So(isNull, ShouldBeTrue)
			})
		})

		Convey("An anonymous entry (nil user) is stored with a NULL user_id", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)

				So(repo.InsertLog(ctx, nil, "create", "booking", bookingA, nil), ShouldBeNil)

				var count int
				So(tx.QueryRow(ctx, `SELECT COUNT(*) FROM activity_log WHERE user_id IS NULL AND resource_id = $1`, bookingA).Scan(&count), ShouldBeNil)
				So(count, ShouldEqual, 1)
			})
		})

		Convey("An unknown user id violates the foreign key", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				unknown := "00000000-0000-4000-8000-000000000000"

				err := repo.InsertLog(ctx, &unknown, "create", "booking", bookingA, nil)

				var pgErr *pgconn.PgError
				So(errors.As(err, &pgErr), ShouldBeTrue)
				So(pgErr.Code, ShouldEqual, "23503")
			})
		})

		Convey("A value outside the allowed lists never reaches the database", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				userID := testutil.InsertRandomTestUser(t, tx)

				err := repo.InsertLog(ctx, &userID, "explode", "booking", bookingA, nil)

				So(errors.Is(err, activitydomain.ErrInvalidEventType), ShouldBeTrue)
			})
		})
	})
}

// insertRaw bypasses the repository so the database CHECK constraints are exercised directly.
func insertRaw(ctx context.Context, tx pgx.Tx, event, resource string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO activity_log (event_type, resource_type, resource_id) VALUES ($1, $2, $3)`, event, resource, bookingA); err != nil {
		return fmt.Errorf("insertRaw: %w", err)
	}

	return nil
}

func TestActivityLogChecksReject_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given the activity_log CHECK constraints from migration 000021", t, func() {
		Convey("An unknown event type is rejected by activity_log_event_type_check", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				var pgErr *pgconn.PgError

				So(errors.As(insertRaw(ctx, tx, "explode", "booking"), &pgErr), ShouldBeTrue)
				So(pgErr.ConstraintName, ShouldEqual, "activity_log_event_type_check")
			})
		})

		Convey("An unknown resource type is rejected by activity_log_resource_type_check", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				var pgErr *pgconn.PgError

				So(errors.As(insertRaw(ctx, tx, "create", "spaceship"), &pgErr), ShouldBeTrue)
				So(pgErr.ConstraintName, ShouldEqual, "activity_log_resource_type_check")
			})
		})
	})
}

func TestActivityLogChecksAccept_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given the activity_log CHECK constraints from migration 000021", t, func() {
		Convey("Every event type the domain allows is accepted by the database", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				for _, event := range []activitydomain.EventType{activitydomain.EventTypeCreate, activitydomain.EventTypeCancel, activitydomain.EventTypeComplete, activitydomain.EventTypeUpdate} {
					So(insertRaw(ctx, tx, string(event), "booking"), ShouldBeNil)
				}
			})
		})

		Convey("Every resource type the domain allows is accepted by the database", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				all := []activitydomain.ResourceType{activitydomain.ResourceTypeBooking, activitydomain.ResourceTypePayment, activitydomain.ResourceTypeArticle, activitydomain.ResourceTypeContent, activitydomain.ResourceTypeCourse}
				for _, resource := range all {
					So(insertRaw(ctx, tx, "create", string(resource)), ShouldBeNil)
				}
			})
		})
	})
}

var activityBase = time.Date(2041, 5, 1, 10, 0, 0, 0, time.UTC)

func TestGetUserActivityEmpty_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a user with no activity", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			repo := newIntegrationRepo(tx)
			userID := testutil.InsertRandomTestUser(t, tx)

			got, total, err := repo.GetUserActivity(ctx, userID, pagination.NewParams(1, 20))

			So(err, ShouldBeNil)
			So(got, ShouldNotBeNil)
			So(got, ShouldBeEmpty)
			So(total, ShouldEqual, 0)
		})
	})
}

func TestGetUserActivityOrder_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a user with three entries", t, func() {
		Convey("Entries come newest first", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				insertAt(ctx, tx, userID, bookingA, activityBase)
				insertAt(ctx, tx, userID, bookingB, activityBase.Add(2*time.Hour))
				insertAt(ctx, tx, userID, bookingC, activityBase.Add(time.Hour))

				got, total, err := repo.GetUserActivity(ctx, userID, pagination.NewParams(1, 20))

				So(err, ShouldBeNil)
				So(total, ShouldEqual, 3)
				So([]string{got[0].ResourceID, got[1].ResourceID, got[2].ResourceID}, ShouldResemble, []string{bookingB, bookingC, bookingA})
			})
		})

		Convey("Entries with the same timestamp keep a stable order across pages", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				for _, resource := range []string{bookingA, bookingB, bookingC} {
					insertAt(ctx, tx, userID, resource, activityBase)
				}

				seen := map[string]bool{}
				for page := 1; page <= 3; page++ {
					got, _, err := repo.GetUserActivity(ctx, userID, pagination.NewParams(page, 1))
					So(err, ShouldBeNil)
					So(got, ShouldHaveLength, 1)
					seen[got[0].ID] = true
				}
				So(seen, ShouldHaveLength, 3)
			})
		})
	})
}

func TestGetUserActivityScope_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a user with three entries", t, func() {
		Convey("Pagination slices the list and keeps the full total", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				userID := testutil.InsertRandomTestUser(t, tx)
				insertAt(ctx, tx, userID, bookingA, activityBase)
				insertAt(ctx, tx, userID, bookingB, activityBase.Add(2*time.Hour))
				insertAt(ctx, tx, userID, bookingC, activityBase.Add(time.Hour))

				first, total, err := repo.GetUserActivity(ctx, userID, pagination.NewParams(1, 2))
				So(err, ShouldBeNil)
				So(total, ShouldEqual, 3)
				So(first, ShouldHaveLength, 2)

				second, total, err := repo.GetUserActivity(ctx, userID, pagination.NewParams(2, 2))
				So(err, ShouldBeNil)
				So(total, ShouldEqual, 3)
				So(second, ShouldHaveLength, 1)
				So(second[0].ResourceID, ShouldEqual, bookingA)
			})
		})

		Convey("A user sees only their own entries, never another user's or anonymous ones", func() {
			testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				repo := newIntegrationRepo(tx)
				me := testutil.InsertRandomTestUser(t, tx)
				other := testutil.InsertRandomTestUser(t, tx)
				insertAt(ctx, tx, me, bookingA, activityBase)
				insertAt(ctx, tx, other, bookingB, activityBase)
				So(repo.InsertLog(ctx, nil, "create", "booking", bookingC, nil), ShouldBeNil)

				got, total, err := repo.GetUserActivity(ctx, me, pagination.NewParams(1, 20))

				So(err, ShouldBeNil)
				So(total, ShouldEqual, 1)
				So(got, ShouldHaveLength, 1)
				So(got[0].ResourceID, ShouldEqual, bookingA)
			})
		})
	})
}
