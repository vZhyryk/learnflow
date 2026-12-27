package supportdomain

import "errors"

// Support chat errors.
var (
	ErrChatNotFound     = errors.New("support chat not found")
	ErrChatClosed       = errors.New("support chat is closed")
	ErrChatAlreadyOpen  = errors.New("support chat is already open")
	ErrOpenChatExists   = errors.New("user already has another open support chat")
	ErrReopenExpired    = errors.New("support chat can no longer be reopened")
	ErrEmptyMessage     = errors.New("message is empty")
	ErrMessageTooLong   = errors.New("message is too long")
	ErrInvalidReply     = errors.New("quoted message is not part of this chat")
	ErrInvalidMessageID = errors.New("invalid message id")
	ErrInvalidClientID  = errors.New("invalid client_id")
	// ErrDuplicateMessage reports that the sender has already stored a message with this client_id.
	ErrDuplicateMessage = errors.New("message already stored")
)
