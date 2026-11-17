package testutil

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	//nolint:staticcheck // project convention — dot-import Convey, same as every *_test.go file
	. "github.com/smartystreets/goconvey/convey"
)

// TestQueryRowMethod covers the shared shape of single-row repository methods (insert ... returning, get by id):
// QueryRow, scan into *T, map pgx.ErrNoRows to notFoundErr, wrap any other error. It also asserts the SQL
// receives wantArgs, which a mock cannot otherwise check. Pass a nil notFoundErr when the method has no
// not-found case (inserts).
//
// scan returns the fake row scan that fills a *T; bind returns the bound method to exercise.
func TestQueryRowMethod[T any](
	t *testing.T,
	methodName string,
	want *T,
	scan func(*T) func(dest ...any) error,
	bind func(*MockQueryRunner) func(ctx context.Context) (*T, error),
	wantArgs []any,
	notFoundErr error,
) {
	Convey("Given a repository", t, func() {
		var scanErr error
		var gotArgs []any
		call := bind(&MockQueryRunner{
			QueryRowFn: func(_ context.Context, _ string, args ...any) pgx.Row {
				gotArgs = args
				if scanErr != nil {
					return &MockRow{ScanFn: func(...any) error { return scanErr }}
				}
				return &MockRow{ScanFn: scan(want)}
			},
		})

		Convey("When the row is found", func() {
			got, err := call(context.Background())
			So(err, ShouldBeNil)
			So(got, ShouldResemble, want)
			So(gotArgs, ShouldResemble, wantArgs)
		})

		if notFoundErr != nil {
			Convey("When no row is found", func() {
				scanErr = pgx.ErrNoRows
				got, err := call(context.Background())
				So(got, ShouldBeNil)
				So(errors.Is(err, notFoundErr), ShouldBeTrue)
			})
		}

		Convey("When the database returns an unexpected error", func() {
			scanErr = ErrDBUnexpected
			got, err := call(context.Background())
			So(got, ShouldBeNil)
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "repository."+methodName)
		})
	})
}
