package supportservice

import (
	"context"
	"errors"
	"fmt"

	auditdomain "learnflow_backend/internal/audit/domain"
	"learnflow_backend/internal/shared/pagination"
	supportdomain "learnflow_backend/internal/support/domain"
)

// GetOpenChat returns the user's open chat, or nil when there is none.
func (s *Service) GetOpenChat(ctx context.Context, userID string) (*supportdomain.Chat, error) {
	chat, err := s.repo.GetOpenChat(ctx, userID)
	if errors.Is(err, supportdomain.ErrChatNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("service.GetOpenChat: %w", err)
	}
	return chat, nil
}

// GetUserChats returns a page of the user's chats and their total.
func (s *Service) GetUserChats(ctx context.Context, userID string, params pagination.Params) ([]*supportdomain.ChatSummary, int, error) {
	list, total, err := s.repo.ListUserChats(ctx, userID, params)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetUserChats: %w", err)
	}
	return list, total, nil
}

// GetChat returns one chat for the staff, as the list shows it.
func (s *Service) GetChat(ctx context.Context, chatID string) (*supportdomain.ChatSummary, error) {
	chat, err := s.repo.GetChatSummary(ctx, chatID)
	if err != nil {
		return nil, fmt.Errorf("service.GetChat: %w", err)
	}
	return chat, nil
}

// GetChats returns a page of every user's chats for the staff; an empty status means both.
func (s *Service) GetChats(ctx context.Context, status supportdomain.ChatStatus, params pagination.Params) ([]*supportdomain.ChatSummary, int, error) {
	list, total, err := s.repo.ListChats(ctx, status, params)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetChats: %w", err)
	}
	return list, total, nil
}

// Close closes an open chat on behalf of the staff and audits it.
func (s *Service) Close(ctx context.Context, chatID, adminID string) error {
	var ownerID string
	err := s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		chat, err := s.lockOpenChat(ctx, chatID)
		if err != nil {
			return err
		}
		ownerID = chat.UserID
		if err := s.repo.CloseChat(ctx, chatID); err != nil {
			return err
		}
		return s.auditChat(ctx, auditdomain.ActionCloseSupportChat, chatID, adminID)
	})
	if err != nil {
		return fmt.Errorf("service.Close: %w", err)
	}
	s.broadcastStatus(ctx, ownerID, chatID, supportdomain.ChatClosed)
	return nil
}

// lockOpenChat locks the chat for the transaction and refuses a closed one.
func (s *Service) lockOpenChat(ctx context.Context, chatID string) (*supportdomain.Chat, error) {
	chat, err := s.repo.GetChatForUpdate(ctx, chatID)
	if err != nil {
		return nil, err
	}
	if chat.Status != supportdomain.ChatOpen {
		return nil, supportdomain.ErrChatClosed
	}
	return chat, nil
}

// Reopen reopens a closed chat: the staff at any time, the user only their own within the reopen window.
func (s *Service) Reopen(ctx context.Context, chatID string, actor supportdomain.Actor) error {
	var ownerID string
	err := s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		chat, err := s.repo.GetChatForUpdate(ctx, chatID)
		if err != nil {
			return err
		}
		if err := s.checkReopen(chat, actor); err != nil {
			return err
		}
		ownerID = chat.UserID
		if err := s.repo.ReopenChat(ctx, chatID); err != nil {
			return err
		}
		if !actor.Staff {
			return nil
		}
		return s.auditChat(ctx, auditdomain.ActionReopenSupportChat, chatID, actor.ID)
	})
	if err != nil {
		return fmt.Errorf("service.Reopen: %w", err)
	}
	s.broadcastStatus(ctx, ownerID, chatID, supportdomain.ChatOpen)
	return nil
}

func (s *Service) checkReopen(chat *supportdomain.Chat, actor supportdomain.Actor) error {
	if !chat.VisibleTo(actor) {
		return supportdomain.ErrChatNotFound
	}
	if chat.Status != supportdomain.ChatClosed {
		return supportdomain.ErrChatAlreadyOpen
	}
	if !actor.Staff && (chat.ClosedAt == nil || s.now().Sub(*chat.ClosedAt) > s.reopenWindow) {
		return supportdomain.ErrReopenExpired
	}
	return nil
}

func (s *Service) broadcastStatus(ctx context.Context, ownerID, chatID string, status supportdomain.ChatStatus) {
	s.broadcaster.Broadcast(ctx, supportdomain.Event{
		Type:       supportdomain.EventStatus,
		ChatUserID: ownerID,
		Status:     &supportdomain.StatusChange{ChatID: chatID, Status: status},
	})
}

func (s *Service) auditChat(ctx context.Context, action auditdomain.AdminActionType, chatID, adminID string) error {
	return s.audit.CreateAdminAction(ctx, &auditdomain.AdminAction{
		AdminUserID: adminID,
		ActionType:  action,
		TargetType:  auditdomain.TargetSupportChat,
		TargetID:    chatID,
	})
}
