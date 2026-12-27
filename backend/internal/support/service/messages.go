package supportservice

import (
	"context"
	"fmt"

	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/validator"
	supportdomain "learnflow_backend/internal/support/domain"
)

// SendUserMessage adds the user's message to their open chat, creating the chat when there is none, and notifies the
// staff, all in one transaction.
func (s *Service) SendUserMessage(ctx context.Context, userID string, msg supportdomain.NewMessage) (*supportdomain.Message, error) {
	if err := msg.Validate(); err != nil {
		return nil, err
	}

	var created *supportdomain.Message
	err := s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		chat, err := s.repo.OpenChatForMessage(ctx, userID)
		if err != nil {
			return err
		}
		if created, err = s.repo.CreateMessage(ctx, chat.ID, userID, msg); err != nil {
			return err
		}
		return s.repo.NotifyStaff(ctx, chat.ID, created.ID)
	})
	if err != nil {
		return nil, fmt.Errorf("service.SendUserMessage: %w", err)
	}
	s.broadcastMessage(ctx, userID, created)
	return created, nil
}

// SendStaffMessage adds a support reply to an open chat.
func (s *Service) SendStaffMessage(ctx context.Context, chatID, staffID string, msg supportdomain.NewMessage) (*supportdomain.Message, error) {
	if err := msg.Validate(); err != nil {
		return nil, err
	}

	var (
		created *supportdomain.Message
		ownerID string
	)
	err := s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		chat, err := s.lockOpenChat(ctx, chatID)
		if err != nil {
			return err
		}
		ownerID = chat.UserID
		if created, err = s.repo.CreateMessage(ctx, chatID, staffID, msg); err != nil {
			return err
		}
		return s.repo.TouchChat(ctx, chatID)
	})
	if err != nil {
		return nil, fmt.Errorf("service.SendStaffMessage: %w", err)
	}
	s.broadcastMessage(ctx, ownerID, created)
	return created, nil
}

func (s *Service) broadcastMessage(ctx context.Context, ownerID string, msg *supportdomain.Message) {
	s.broadcaster.Broadcast(ctx, supportdomain.Event{Type: supportdomain.EventMessage, ChatUserID: ownerID, Message: msg})
}

// checkVisible returns the chat; someone else's looks missing to a non-staff actor.
func (s *Service) checkVisible(ctx context.Context, chatID string, actor supportdomain.Actor) (*supportdomain.Chat, error) {
	chat, err := s.repo.GetChat(ctx, chatID)
	if err != nil {
		return nil, err
	}
	if !chat.VisibleTo(actor) {
		return nil, supportdomain.ErrChatNotFound
	}
	return chat, nil
}

// GetMessages returns a page of a chat's messages, newest first, and their total.
func (s *Service) GetMessages(ctx context.Context, chatID string, actor supportdomain.Actor, params pagination.Params) ([]*supportdomain.Message, int, error) {
	if _, err := s.checkVisible(ctx, chatID, actor); err != nil {
		return nil, 0, fmt.Errorf("service.GetMessages: %w", err)
	}
	list, total, err := s.repo.ListMessages(ctx, chatID, params)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetMessages: %w", err)
	}
	return list, total, nil
}

// GetMessagesAfter returns what followed afterID, oldest first, for a client that reconnected; hasMore says that the
// page is full and the rest has to be asked for after its last message.
func (s *Service) GetMessagesAfter(ctx context.Context, chatID, afterID string, actor supportdomain.Actor) ([]*supportdomain.Message, bool, error) {
	if !validator.IsValidUUID(afterID) {
		return nil, false, supportdomain.ErrInvalidMessageID
	}
	if _, err := s.checkVisible(ctx, chatID, actor); err != nil {
		return nil, false, fmt.Errorf("service.GetMessagesAfter: %w", err)
	}
	list, err := s.repo.ListMessagesAfter(ctx, chatID, afterID, supportdomain.MaxMessagesAfter+1)
	if err != nil {
		return nil, false, fmt.Errorf("service.GetMessagesAfter: %w", err)
	}
	if len(list) > supportdomain.MaxMessagesAfter {
		return list[:supportdomain.MaxMessagesAfter], true, nil
	}
	return list, false, nil
}

// MarkRead marks the other side's messages up to upToID as read and returns how many changed.
func (s *Service) MarkRead(ctx context.Context, chatID, upToID string, actor supportdomain.Actor) (int64, error) {
	if !validator.IsValidUUID(upToID) {
		return 0, supportdomain.ErrInvalidMessageID
	}
	chat, err := s.checkVisible(ctx, chatID, actor)
	if err != nil {
		return 0, fmt.Errorf("service.MarkRead: %w", err)
	}
	changed, err := s.markRead(ctx, chatID, upToID, actor)
	if err != nil {
		return 0, fmt.Errorf("service.MarkRead: %w", err)
	}
	if changed > 0 {
		s.broadcaster.Broadcast(ctx, supportdomain.Event{
			Type:       supportdomain.EventRead,
			ChatUserID: chat.UserID,
			Read:       &supportdomain.ReadReceipt{ChatID: chatID, UpTo: upToID, Count: changed, ByStaff: actor.Staff},
		})
	}
	return changed, nil
}

// markRead also clears the staff notifications; the chat lock keeps a new message from losing its notification.
func (s *Service) markRead(ctx context.Context, chatID, upToID string, actor supportdomain.Actor) (int64, error) {
	if !actor.Staff {
		return s.repo.MarkRead(ctx, chatID, upToID, false)
	}

	var changed int64
	err := s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		if _, err := s.repo.GetChatForUpdate(ctx, chatID); err != nil {
			return err
		}
		var err error
		if changed, err = s.repo.MarkRead(ctx, chatID, upToID, true); err != nil || changed == 0 {
			return err
		}
		return s.repo.ReadStaffNotifications(ctx, chatID)
	})
	return changed, err
}

// CountUnread returns how many support replies the user has not read.
func (s *Service) CountUnread(ctx context.Context, userID string) (int, error) {
	unread, err := s.repo.CountUnread(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("service.CountUnread: %w", err)
	}
	return unread, nil
}
