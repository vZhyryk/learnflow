package testutil

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DeleteSupportChats removes the committed chats of userID with their messages, notifications and audit rows.
func DeleteSupportChats(t *testing.T, pool *pgxpool.Pool, userID string) {
	t.Helper()

	ctx := context.Background()
	rows, err := pool.Query(ctx, `SELECT id::text FROM support_chats WHERE user_id = $1`, userID)
	if err != nil {
		t.Errorf("testutil.DeleteSupportChats: %v", err)
		return
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Errorf("testutil.DeleteSupportChats: %v", err)
		return
	}
	for _, id := range ids {
		DeleteAdminActionsByTarget(t, pool, id)
	}
	for _, query := range []string{
		`DELETE FROM notifications WHERE payload_json->>'chat_id' IN (SELECT id::text FROM support_chats WHERE user_id = $1)`,
		`UPDATE support_messages SET reply_to_message_id = NULL WHERE chat_id IN (SELECT id FROM support_chats WHERE user_id = $1)`,
		`DELETE FROM support_messages WHERE chat_id IN (SELECT id FROM support_chats WHERE user_id = $1)`,
		`DELETE FROM support_chats WHERE user_id = $1`,
	} {
		if _, err := pool.Exec(ctx, query, userID); err != nil {
			t.Errorf("testutil.DeleteSupportChats: %v", err)
		}
	}
}
