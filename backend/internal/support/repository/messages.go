package supportrepository

import (
	"context"
	"errors"
	"fmt"

	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/repository"
	supportdomain "learnflow_backend/internal/support/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	replyConstraint    = "support_messages_reply_to_fkey"
	clientIDConstraint = "idx_support_messages_sender_id_client_message_id_unique"
)

// CreateMessage stores a message; a quoted message from another chat is rejected by the composite foreign key.
func (rep *Repository) CreateMessage(ctx context.Context, chatID, senderID string, msg supportdomain.NewMessage) (*supportdomain.Message, error) {
	var replyTo *string
	if msg.ReplyToMessageID != "" {
		replyTo = &msg.ReplyToMessageID
	}

	var clientID *string
	if msg.ClientID != "" {
		clientID = &msg.ClientID
	}

	created, err := scanMessage(rep.QueryRunner(ctx).QueryRow(ctx, createMessageSQL, chatID, senderID, msg.Body, replyTo, clientID))
	if db.IsUniqueViolation(err, clientIDConstraint) {
		return nil, supportdomain.ErrDuplicateMessage
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == replyConstraint {
		return nil, supportdomain.ErrInvalidReply
	}
	if err != nil {
		return nil, fmt.Errorf("repository.CreateMessage: %w", err)
	}
	return created, nil
}

// GetMessageByClientID finds what the sender has already stored under clientID.
func (rep *Repository) GetMessageByClientID(ctx context.Context, senderID, clientID string) (*supportdomain.Message, bool, error) {
	msg, err := scanMessage(rep.QueryRunner(ctx).QueryRow(ctx, getMessageByClientIDSQL, senderID, clientID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("repository.GetMessageByClientID: %w", err)
	}
	return msg, true, nil
}

// MessageInChat reports whether the message belongs to the chat.
func (rep *Repository) MessageInChat(ctx context.Context, chatID, messageID string) (bool, error) {
	var found bool
	if err := rep.QueryRunner(ctx).QueryRow(ctx, messageInChatSQL, chatID, messageID).Scan(&found); err != nil {
		return false, fmt.Errorf("repository.MessageInChat: %w", err)
	}
	return found, nil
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

// MarkNotificationsRead marks one side's notifications of the chat read once that side has nothing unread.
func (rep *Repository) MarkNotificationsRead(ctx context.Context, chatID string, readerIsStaff bool) error {
	if _, err := rep.QueryRunner(ctx).Exec(ctx, markNotificationsReadSQL, chatID, readerIsStaff); err != nil {
		return fmt.Errorf("repository.MarkNotificationsRead: %w", err)
	}
	return nil
}

// NotifyUser writes an in-app notification for the chat owner who has no unread one for the chat.
func (rep *Repository) NotifyUser(ctx context.Context, chatID, messageID string) error {
	if _, err := rep.QueryRunner(ctx).Exec(ctx, notifyUserSQL, chatID, messageID); err != nil {
		return fmt.Errorf("repository.NotifyUser: %w", err)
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
