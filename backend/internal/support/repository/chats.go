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
)

const openChatConstraint = "idx_support_chats_user_id_open_unique"

func (rep *Repository) queryChat(ctx context.Context, method, query, arg string) (*supportdomain.Chat, error) {
	chat, err := scanChat(rep.QueryRunner(ctx).QueryRow(ctx, query, arg))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, supportdomain.ErrChatNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.%s: %w", method, err)
	}
	return chat, nil
}

// OpenChatForMessage returns the user's open chat, creating it when there is none.
func (rep *Repository) OpenChatForMessage(ctx context.Context, userID string) (*supportdomain.Chat, error) {
	return rep.queryChat(ctx, "OpenChatForMessage", openChatForMessageSQL, userID)
}

// GetChat returns a chat by id.
func (rep *Repository) GetChat(ctx context.Context, chatID string) (*supportdomain.Chat, error) {
	return rep.queryChat(ctx, "GetChat", getChatSQL, chatID)
}

// GetChatForUpdate returns a chat by id and locks its row.
func (rep *Repository) GetChatForUpdate(ctx context.Context, chatID string) (*supportdomain.Chat, error) {
	return rep.queryChat(ctx, "GetChatForUpdate", getChatForUpdateSQL, chatID)
}

// GetOpenChat returns the user's open chat.
func (rep *Repository) GetOpenChat(ctx context.Context, userID string) (*supportdomain.Chat, error) {
	return rep.queryChat(ctx, "GetOpenChat", getOpenChatSQL, userID)
}

// GetChatSummary returns a chat as the staff list shows it.
func (rep *Repository) GetChatSummary(ctx context.Context, chatID string) (*supportdomain.ChatSummary, error) {
	summary, err := scanChatSummary(rep.QueryRunner(ctx).QueryRow(ctx, getChatSummarySQL, chatID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, supportdomain.ErrChatNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.GetChatSummary: %w", err)
	}
	return summary, nil
}

// ListUserChats returns a page of the user's chats, newest first, and their total.
func (rep *Repository) ListUserChats(ctx context.Context, userID string, params pagination.Params) ([]*supportdomain.ChatSummary, int, error) {
	return repository.GetCountAndParseListWithArgs(ctx, &rep.BaseRepository, listUserChatsSQL, countUserChatsSQL,
		"ListUserChats", &params, scanChatSummary, []any{userID})
}

// ListChats returns a page of all chats, open first, and their total.
func (rep *Repository) ListChats(ctx context.Context, status supportdomain.ChatStatus, params pagination.Params) ([]*supportdomain.ChatSummary, int, error) {
	return repository.GetCountAndParseListWithArgs(ctx, &rep.BaseRepository, listChatsSQL, countChatsSQL,
		"ListChats", &params, scanChatSummary, []any{string(status)})
}

func (rep *Repository) execChat(ctx context.Context, method, query, chatID string, noRowsErr error) error {
	tag, err := rep.QueryRunner(ctx).Exec(ctx, query, chatID)
	if db.IsUniqueViolation(err, openChatConstraint) {
		return supportdomain.ErrOpenChatExists
	}
	if err != nil {
		return fmt.Errorf("repository.%s: %w", method, err)
	}
	if tag.RowsAffected() == 0 {
		return noRowsErr
	}
	return nil
}

// TouchChat bumps the chat's updated_at.
func (rep *Repository) TouchChat(ctx context.Context, chatID string) error {
	return rep.execChat(ctx, "TouchChat", touchChatSQL, chatID, supportdomain.ErrChatNotFound)
}

// CloseChat closes an open chat.
func (rep *Repository) CloseChat(ctx context.Context, chatID string) error {
	return rep.execChat(ctx, "CloseChat", closeChatSQL, chatID, supportdomain.ErrChatClosed)
}

// ReopenChat reopens a closed chat.
func (rep *Repository) ReopenChat(ctx context.Context, chatID string) error {
	return rep.execChat(ctx, "ReopenChat", reopenChatSQL, chatID, supportdomain.ErrChatAlreadyOpen)
}
