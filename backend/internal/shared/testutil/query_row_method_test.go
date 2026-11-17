package testutil

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"learnflow_backend/internal/shared/repository"

	"github.com/jackc/pgx/v5"
)

type fakeRow struct{ ID string }

var errFakeNotFound = errors.New("fake not found")

func scanFakeRow(item *fakeRow) func(dest ...any) error {
	return func(dest ...any) error {
		*CastStr(dest[0], 0) = item.ID
		return nil
	}
}

func fakeGetRow(runner *MockQueryRunner) func(context.Context) (*fakeRow, error) {
	repo := &repository.BaseRepository{DB: runner}

	return func(ctx context.Context) (*fakeRow, error) {
		var row fakeRow
		err := repo.QueryRunner(ctx).QueryRow(ctx, "select", "arg-1").Scan(&row.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errFakeNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("repository.GetRow: %w", err)
		}

		return &row, nil
	}
}

func TestTestQueryRowMethod(t *testing.T) {
	TestQueryRowMethod(t, "GetRow", &fakeRow{ID: "row-1"}, scanFakeRow, fakeGetRow, []any{"arg-1"}, errFakeNotFound)
}

func TestTestQueryRowMethodWithoutNotFound(t *testing.T) {
	TestQueryRowMethod(t, "GetRow", &fakeRow{ID: "row-1"}, scanFakeRow,
		func(runner *MockQueryRunner) func(context.Context) (*fakeRow, error) {
			call := fakeGetRow(runner)
			return func(ctx context.Context) (*fakeRow, error) {
				row, err := call(ctx)
				if errors.Is(err, errFakeNotFound) {
					return nil, fmt.Errorf("repository.GetRow: %w", err)
				}
				return row, err
			}
		},
		[]any{"arg-1"}, nil)
}

func fakeExec(runner *MockQueryRunner) func(ctx context.Context, id, arg string) error {
	return func(ctx context.Context, id, arg string) error {
		tag, err := runner.Exec(ctx, "update", id, arg)
		if err != nil {
			return fmt.Errorf("repository.Touch: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return errFakeNotFound
		}

		return nil
	}
}

func TestTestExecMethodArgOrder(t *testing.T) {
	TestExecMethodArgOrder(t, "Touch", fakeExec, errFakeNotFound)
}

func TestTestExecMethod(t *testing.T) {
	TestExecMethod(t, "Touch", fakeExec, errFakeNotFound)
}
