//go:build integration

package worker

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"

	"github.com/jackc/pgx/v5"
	. "github.com/smartystreets/goconvey/convey"
)

// supportFixture inserts a chat and its messages; age is how long ago a message was written.
type supportFixture struct {
	ctx    context.Context
	tx     pgx.Tx
	userID string
	chatID string
}

func (f *supportFixture) message(senderID string, age time.Duration) string {
	var id string
	So(f.tx.QueryRow(f.ctx, `INSERT INTO support_messages (chat_id, sender_id, body, created_at)
		VALUES ($1, $2, 'hi', now() - make_interval(secs => $3)) RETURNING id`, f.chatID, senderID, age.Seconds()).Scan(&id), ShouldBeNil)
	return id
}

// queued returns the payloads queued for this chat under event.
func (f *supportFixture) queued(event events.EventType) []events.SupportUnreadPayload {
	rows, err := f.tx.Query(f.ctx, `SELECT payload_json FROM event_outbox WHERE aggregate_id = $1 AND event_type = $2`, f.chatID, event)
	So(err, ShouldBeNil)
	raws, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	So(err, ShouldBeNil)
	payloads := make([]events.SupportUnreadPayload, len(raws))
	for i, raw := range raws {
		So(json.Unmarshal(raw, &payloads[i]), ShouldBeNil)
	}
	return payloads
}

func (f *supportFixture) forRecipient(event events.EventType, recipientID string) (found []events.SupportUnreadPayload) {
	for _, p := range f.queued(event) {
		if p.RecipientID == recipientID {
			found = append(found, p)
		}
	}
	return found
}

func TestSupportUnreadQueries_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a chat with an admin among the staff", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			f := &supportFixture{ctx: ctx, tx: tx, userID: testutil.InsertRandomTestUser(t, tx)}
			adminID := testutil.InsertRandomTestUser(t, tx)
			_, err := tx.Exec(ctx, `UPDATE users SET role = 'admin' WHERE id = $1`, adminID)
			So(err, ShouldBeNil)
			staff := func(role, status string) string {
				id := testutil.InsertRandomTestUser(t, tx)
				_, err := tx.Exec(ctx, `UPDATE users SET role = $2, status = $3 WHERE id = $1`, id, role, status)
				So(err, ShouldBeNil)
				return id
			}
			So(tx.QueryRow(ctx, `INSERT INTO support_chats (user_id) VALUES ($1) RETURNING id`, f.userID).Scan(&f.chatID), ShouldBeNil)
			run := func() { So(queueSupportUnread(ctx, tx), ShouldBeNil) }

			Convey("A fresh message queues nothing", func() {
				f.message(f.userID, time.Minute)
				run()
				So(f.queued(events.EventSupportMessageUnread), ShouldBeEmpty)
			})

			Convey("An old unread batch queues one email per staff member until the chat is read", func() {
				oldest := f.message(f.userID, 4*time.Hour)
				f.message(f.userID, time.Minute)
				run()
				run()

				got := f.forRecipient(events.EventSupportMessageUnread, adminID)
				So(got, ShouldHaveLength, 1)
				So(got[0].Count, ShouldEqual, 2)
				So(got[0].MessageID, ShouldEqual, oldest)
				So(got[0].Email, ShouldNotBeEmpty)
				So(f.queued(events.EventSupportReplyUnread), ShouldBeEmpty)

				// A newer message of the same unread batch sends nothing more; after reading, a new batch does.
				f.message(f.userID, 4*time.Hour)
				run()
				So(f.forRecipient(events.EventSupportMessageUnread, adminID), ShouldHaveLength, 1)
				_, err := tx.Exec(ctx, `UPDATE support_messages SET read_at = now() WHERE chat_id = $1`, f.chatID)
				So(err, ShouldBeNil)
				f.message(f.userID, 4*time.Hour)
				run()
				So(f.forRecipient(events.EventSupportMessageUnread, adminID), ShouldHaveLength, 2)
			})

			Convey("A subadmin is emailed too and a blocked admin is not", func() {
				subAdminID, blockedID := staff("subadmin", "active"), staff("admin", "blocked")
				f.message(f.userID, 4*time.Hour)
				run()

				So(f.forRecipient(events.EventSupportMessageUnread, subAdminID), ShouldHaveLength, 1)
				So(f.forRecipient(events.EventSupportMessageUnread, blockedID), ShouldBeEmpty)
			})

			Convey("An old unread reply queues an email to the user, even in a closed chat", func() {
				f.message(adminID, 4*time.Hour)
				_, err := tx.Exec(ctx, `UPDATE support_chats SET status = 'closed', closed_at = now() WHERE id = $1`, f.chatID)
				So(err, ShouldBeNil)
				run()

				So(f.forRecipient(events.EventSupportReplyUnread, f.userID), ShouldHaveLength, 1)
				So(f.queued(events.EventSupportMessageUnread), ShouldBeEmpty)
			})

			Convey("A closed chat and an inactive recipient queue nothing", func() {
				f.message(adminID, 4*time.Hour)
				f.message(f.userID, 4*time.Hour)
				_, err := tx.Exec(ctx, `UPDATE users SET status = 'blocked' WHERE id = $1`, f.userID)
				So(err, ShouldBeNil)
				_, err = tx.Exec(ctx, `UPDATE support_chats SET status = 'closed', closed_at = now() WHERE id = $1`, f.chatID)
				So(err, ShouldBeNil)
				run()

				So(f.queued(events.EventSupportReplyUnread), ShouldBeEmpty)
				So(f.queued(events.EventSupportMessageUnread), ShouldBeEmpty)
			})
		})
	})
}

func TestSupportUnreadBlockedUser_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given a blocked user's open chat with an old unread message", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			f := &supportFixture{ctx: ctx, tx: tx, userID: testutil.InsertRandomTestUser(t, tx)}
			_, err := tx.Exec(ctx, `UPDATE users SET role = 'admin' WHERE id = $1`, testutil.InsertRandomTestUser(t, tx))
			So(err, ShouldBeNil)
			So(tx.QueryRow(ctx, `INSERT INTO support_chats (user_id) VALUES ($1) RETURNING id`, f.userID).Scan(&f.chatID), ShouldBeNil)
			f.message(f.userID, 4*time.Hour)
			_, err = tx.Exec(ctx, `UPDATE users SET status = 'blocked' WHERE id = $1`, f.userID)
			So(err, ShouldBeNil)

			Convey("No staff email is queued", func() {
				So(queueSupportUnread(ctx, tx), ShouldBeNil)
				So(f.queued(events.EventSupportMessageUnread), ShouldBeEmpty)
			})
		})
	})
}

func TestSupportUnreadReactivatedUser_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given an old unread reply to a blocked user", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			f := &supportFixture{ctx: ctx, tx: tx, userID: testutil.InsertRandomTestUser(t, tx)}
			So(tx.QueryRow(ctx, `INSERT INTO support_chats (user_id) VALUES ($1) RETURNING id`, f.userID).Scan(&f.chatID), ShouldBeNil)
			f.message(testutil.InsertRandomTestUser(t, tx), 4*time.Hour)
			setStatus := func(status string) {
				_, err := tx.Exec(ctx, `UPDATE users SET status = $2 WHERE id = $1`, f.userID, status)
				So(err, ShouldBeNil)
			}
			setStatus("blocked")
			So(queueSupportUnread(ctx, tx), ShouldBeNil)
			So(f.queued(events.EventSupportReplyUnread), ShouldBeEmpty)

			Convey("The email is queued once they are unblocked", func() {
				setStatus("active")
				So(queueSupportUnread(ctx, tx), ShouldBeNil)
				So(f.forRecipient(events.EventSupportReplyUnread, f.userID), ShouldHaveLength, 1)
			})
		})
	})
}

func TestSupportUnreadNoActiveStaff_Integration(t *testing.T) {
	pool := testutil.NewTestPool(t)

	Convey("Given an old unread message while no staff account is active", t, func() {
		testutil.WithTestTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			f := &supportFixture{ctx: ctx, tx: tx, userID: testutil.InsertRandomTestUser(t, tx)}
			adminID := testutil.InsertRandomTestUser(t, tx)
			_, err := tx.Exec(ctx, `UPDATE users SET role = 'admin' WHERE id = $1`, adminID)
			So(err, ShouldBeNil)
			_, err = tx.Exec(ctx, `UPDATE users SET status = 'blocked' WHERE role IN ('admin', 'subadmin')`)
			So(err, ShouldBeNil)
			So(tx.QueryRow(ctx, `INSERT INTO support_chats (user_id) VALUES ($1) RETURNING id`, f.userID).Scan(&f.chatID), ShouldBeNil)
			f.message(f.userID, 4*time.Hour)
			So(queueSupportUnread(ctx, tx), ShouldBeNil)
			So(f.queued(events.EventSupportMessageUnread), ShouldBeEmpty)

			Convey("The staff email is queued once an account is active again", func() {
				_, err := tx.Exec(ctx, `UPDATE users SET status = 'active' WHERE id = $1`, adminID)
				So(err, ShouldBeNil)
				So(queueSupportUnread(ctx, tx), ShouldBeNil)
				So(f.forRecipient(events.EventSupportMessageUnread, adminID), ShouldHaveLength, 1)
			})
		})
	})
}
