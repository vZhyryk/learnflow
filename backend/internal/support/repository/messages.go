package supportrepository

import (
	"context"
	"errors"
	"fmt"

	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/repository"
	supportdomain "learnflow_backend/internal/support/domain"

	"github.com/jackc/pgx/v5/pgconn"
)

const replyConstraint = "support_messages_reply_to_fkey"

// CreateMessage stores a message; a quoted message from another chat is rejected by the composite foreign key.
func (rep *Repository) CreateMessage(ctx context.Context, chatID, senderID string, msg supportdomain.NewMessage) (*supportdomain.Message, error) {
	var replyTo *string
	if msg.ReplyToMessageID != "" {
		replyTo = &msg.ReplyToMessageID
	}

	created, err := scanMessage(rep.QueryRunner(ctx).QueryRow(ctx, createMessageSQL, chatID, senderID, msg.Body, replyTo))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == replyConstraint {
		return nil, supportdomain.ErrInvalidReply
	}
	if err != nil {
		return nil, fmt.Errorf("repository.CreateMessage: %w", err)
	}
	return created, nil
}

// ListMessages returns a page of the chat's messages, newest first, and their total.
func (rep *Repository) ListMessages(ctx context.Context, chatID string, params pagination.Params) ([]*supportdomain.Message, int, error) {
	return repository.GetCountAndParseListWithArgs(ctx, &rep.BaseRepository, listMessagesSQL, countMessagesSQL,
		"ListMessages", &params, scanMessage, []any{chatID})
}

// ListMessagesAfter returns up to limit messages that follow afterID, oldest first.
func (rep *Repository) ListMessagesAfter(ctx context.Context, chatID, afterID string, limit int) ([]*supportdomain.Message, error) {
	return repository.GetAndParseListWithArgs(ctx, &rep.BaseRepository, listMessagesAfterSQL,
		"ListMessagesAfter", nil, scanMessage, []any{chatID, afterID, limit})
}

// MarkRead marks the other side's messages up to upToID as read.
func (rep *Repository) MarkRead(ctx context.Context, chatID, upToID string, readerIsStaff bool) (int64, error) {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, markReadSQL, chatID, upToID, readerIsStaff)
	if err != nil {
		return 0, fmt.Errorf("repository.MarkRead: %w", err)
	}
	return tag.RowsAffected(), nil
}

// ReadStaffNotifications marks the chat's staff notifications read once no message of the user is unread.
func (rep *Repository) ReadStaffNotifications(ctx context.Context, chatID string) error {
	if _, err := rep.QueryRunner(ctx).Exec(ctx, readStaffNotificationsSQL, chatID); err != nil {
		return fmt.Errorf("repository.ReadStaffNotifications: %w", err)
	}
	return nil
}

// CountUnread counts the staff messages the user has not read.
func (rep *Repository) CountUnread(ctx context.Context, userID string) (int, error) {
	var unread int
	if err := rep.QueryRunner(ctx).QueryRow(ctx, countUnreadSQL, userID).Scan(&unread); err != nil {
		return 0, fmt.Errorf("repository.CountUnread: %w", err)
	}
	return unread, nil
}

// NotifyStaff writes an in-app notification for each active admin and subadmin who has no unread one for the chat.
func (rep *Repository) NotifyStaff(ctx context.Context, chatID, messageID string) error {
	if _, err := rep.QueryRunner(ctx).Exec(ctx, notifyStaffSQL, chatID, messageID); err != nil {
		return fmt.Errorf("repository.NotifyStaff: %w", err)
	}
	return nil
}
