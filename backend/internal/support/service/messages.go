package supportservice

import (
	"context"
	"errors"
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

	return s.once(ctx, userID, msg.ClientID, func() (*supportdomain.Message, error) {
		return s.storeUserMessage(ctx, userID, msg)
	})
}

// once returns what is already stored under clientID instead of sending it again, also when two sends race.
func (s *Service) once(ctx context.Context, senderID, clientID string, send func() (*supportdomain.Message, error)) (*supportdomain.Message, error) {
	if clientID == "" {
		return send()
	}
	stored, found, err := s.repo.GetMessageByClientID(ctx, senderID, clientID)
	if err != nil {
		return nil, fmt.Errorf("service.once: %w", err)
	}
	if found {
		return stored, nil
	}

	created, err := send()
	if !errors.Is(err, supportdomain.ErrDuplicateMessage) {
		return created, err
	}
	if stored, found, err = s.repo.GetMessageByClientID(ctx, senderID, clientID); err != nil || !found {
		return nil, fmt.Errorf("service.once: reload duplicate: %w", errors.Join(supportdomain.ErrDuplicateMessage, err))
	}
	return stored, nil
}

func (s *Service) storeUserMessage(ctx context.Context, userID string, msg supportdomain.NewMessage) (*supportdomain.Message, error) {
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

	sent, err := s.once(ctx, staffID, msg.ClientID, func() (*supportdomain.Message, error) {
		return s.storeStaffMessage(ctx, chatID, staffID, msg)
	})
	// A client_id reused for another chat must not pass for a message of this one.
	if err == nil && sent.ChatID != chatID {
		return nil, supportdomain.ErrInvalidClientID
	}
	return sent, err
}

func (s *Service) storeStaffMessage(ctx context.Context, chatID, staffID string, msg supportdomain.NewMessage) (*supportdomain.Message, error) {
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
		if err := s.repo.NotifyUser(ctx, chatID, created.ID); err != nil {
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
	// Nothing newer and an unknown afterID look the same; only the first is an empty answer.
	if len(list) == 0 {
		found, err := s.repo.MessageInChat(ctx, chatID, afterID)
		if err != nil {
			return nil, false, fmt.Errorf("service.GetMessagesAfter: %w", err)
		}
		if !found {
			return nil, false, supportdomain.ErrInvalidMessageID
		}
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

// markRead also clears the reader's notifications; the chat lock keeps a new message from losing its own.
func (s *Service) markRead(ctx context.Context, chatID, upToID string, actor supportdomain.Actor) (int64, error) {
	var changed int64
	err := s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		if _, err := s.repo.GetChatForUpdate(ctx, chatID); err != nil {
			return err
		}
		var err error
		if changed, err = s.repo.MarkRead(ctx, chatID, upToID, actor.Staff); err != nil || changed == 0 {
			return err
		}
		return s.repo.MarkNotificationsRead(ctx, chatID, actor.Staff)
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
