package supportrepository

import (
	"learnflow_backend/internal/shared/repository"
	supportdomain "learnflow_backend/internal/support/domain"
)

func scanChat(row repository.RowScanner) (*supportdomain.Chat, error) {
	chat := &supportdomain.Chat{}
	if err := row.Scan(&chat.ID, &chat.UserID, &chat.Status, &chat.CreatedAt, &chat.UpdatedAt, &chat.ClosedAt); err != nil {
		return nil, err
	}
	return chat, nil
}

func scanChatSummary(row repository.RowScanner) (*supportdomain.ChatSummary, error) {
	s := &supportdomain.ChatSummary{}
	if err := row.Scan(&s.ID, &s.UserID, &s.Status, &s.CreatedAt, &s.UpdatedAt, &s.ClosedAt, &s.UserName, &s.UnreadCount); err != nil {
		return nil, err
	}
	return s, nil
}

func scanMessage(row repository.RowScanner) (*supportdomain.Message, error) {
	m := &supportdomain.Message{}
	err := row.Scan(&m.ID, &m.ChatID, &m.SenderID, &m.FromStaff, &m.Body, &m.ReadAt, &m.CreatedAt, &m.ReplyToMessageID, &m.ReplyToBody, &m.ReplyToFromStaff)
	if err != nil {
		return nil, err
	}
	return m, nil
}
