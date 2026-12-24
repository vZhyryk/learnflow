//go:build integration

package authrepository

import (
	"context"
	"errors"
	authdomain "learnflow_backend/internal/auth/domain"
	"learnflow_backend/internal/shared/repository"
	"learnflow_backend/internal/shared/testutil"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

func TestDeletedAccountKeepsEmail_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a deleted account", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			repo := &Repository{repository.BaseRepository{DB: tx}}
			email := "kept-" + uniqueSuffix() + "@example.com"
			id := testutil.InsertTestUser(t, tx, email)
			_, err := tx.Exec(context.Background(), `UPDATE users SET status = 'deleted', deleted_at = now() WHERE id = $1`, id)
			So(err, ShouldBeNil)

			Convey("When creating a user with its email in another case", func() {
				_, err := repo.CreateUser(ctx, &authdomain.User{Email: strings.ToUpper(email), PasswordHash: "hash", Role: authdomain.RoleUser})

				So(errors.Is(err, authdomain.ErrUserAlreadyExists), ShouldBeTrue)
			})

			Convey("When another user changes their email to it", func() {
				other := testutil.InsertRandomTestUser(t, tx)

				err := repo.UpdateEmail(ctx, other, email)

				So(errors.Is(err, authdomain.ErrEmailAlreadyInUse), ShouldBeTrue)
			})
		})
	})
}
