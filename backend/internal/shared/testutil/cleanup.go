package testutil

import (
	"context"
	"io"
	"testing"

	"learnflow_backend/internal/infrastructure/db"

	"github.com/redis/go-redis/v9"
)

// CleanupClose registers a test cleanup that closes c; a failure is logged instead of silently ignored.
func CleanupClose(t *testing.T, c io.Closer) {
	t.Helper()

	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Logf("cleanup close: %v", err)
		}
	})
}

// CleanupExec registers a best-effort cleanup statement for throwaway test data; a failure is logged, not fatal.
func CleanupExec(t *testing.T, q db.QueryRunner, sql string, args ...any) {
	t.Helper()

	t.Cleanup(func() {
		if _, err := q.Exec(context.Background(), sql, args...); err != nil {
			t.Logf("cleanup exec: %v", err)
		}
	})
}

// CleanupRedisKey deletes key now and again when the test ends, so a throttle or lock key never leaks between runs.
func CleanupRedisKey(t *testing.T, c *redis.Client, key string) {
	t.Helper()

	del := func() {
		if err := c.Del(context.Background(), key).Err(); err != nil {
			t.Logf("cleanup redis key %s: %v", key, err)
		}
	}
	del()
	t.Cleanup(del)
}
