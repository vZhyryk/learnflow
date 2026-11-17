package testutil

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	//nolint:staticcheck // project convention — dot-import Convey, same as every *_test.go file
	. "github.com/smartystreets/goconvey/convey"
)

const (
	// ExecTestID and ExecTestArg are the two arguments TestExecMethod passes to the bound method.
	ExecTestID  = "item-123"
	ExecTestArg = "user-1"
)

// TestExecMethod covers the shared shape of Publish/Archive/Delete-style repository
// methods: Exec, map 0 rows affected to notFoundErr, wrap any other error. Per
// go-testing.md's coverage-per-branch rule and its "consolidate into a shared generic
// helper" guidance once 2+ packages have a near-identical version.
//
// bind receives the MockQueryRunner for the test case and returns the bound repository
// method to exercise.
func TestExecMethod(
	t *testing.T,
	methodName string,
	bind func(*MockQueryRunner) func(ctx context.Context, id, userID string) error,
	notFoundErr error,
) {
	runExecMethod(t, methodName, bind, notFoundErr, false)
}

// TestExecMethodArgOrder is TestExecMethod that also asserts the SQL arguments begin with (ExecTestID, ExecTestArg)
// in that order; further arguments are not checked. A mock ignores the SQL text, so a swapped pair would otherwise
// pass every unit test and only fail against real Postgres. bind adapts a method with another parameter order.
func TestExecMethodArgOrder(
	t *testing.T,
	methodName string,
	bind func(*MockQueryRunner) func(ctx context.Context, id, arg string) error,
	notFoundErr error,
) {
	runExecMethod(t, methodName, bind, notFoundErr, true)
}

func runExecMethod(
	t *testing.T,
	methodName string,
	bind func(*MockQueryRunner) func(ctx context.Context, id, arg string) error,
	notFoundErr error,
	checkArgOrder bool,
) {
	Convey("Given a repository", t, func() {
		var execTag pgconn.CommandTag
		var execErr error
		var gotArgs []any
		call := bind(&MockQueryRunner{
			ExecFn: func(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
				gotArgs = args
				return execTag, execErr
			},
		})

		Convey("When it succeeds", func() {
			execTag = pgconn.NewCommandTag("UPDATE 1")
			So(call(context.Background(), ExecTestID, ExecTestArg), ShouldBeNil)
			if checkArgOrder {
				So(len(gotArgs), ShouldBeGreaterThanOrEqualTo, 2)
				So(gotArgs[:2], ShouldResemble, []any{ExecTestID, ExecTestArg})
			}
		})

		Convey("When no row is matched (not found)", func() {
			execTag = pgconn.NewCommandTag("UPDATE 0")
			err := call(context.Background(), "unknown", ExecTestArg)
			So(errors.Is(err, notFoundErr), ShouldBeTrue)
		})

		Convey("When the database returns an unexpected error", func() {
			execErr = ErrDBUnexpected
			err := call(context.Background(), ExecTestID, ExecTestArg)
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "repository."+methodName)
		})
	})
}
