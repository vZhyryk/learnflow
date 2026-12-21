package usersdomain

// NotificationPreferences holds the opt-out email flags of a user; every other email is mandatory. The support flags are
// stored but enforced only once the support chat exists (Phase 4.1); the seven flags dropped in migration 000021 are rejected.
type NotificationPreferences struct {
	EmailOnAnnouncement   bool `json:"email_on_announcement"`
	EmailOnSupportReply   bool `json:"email_on_support_reply"`
	EmailOnSupportMessage bool `json:"email_on_support_message"`
}

// DefaultNotificationPreferences matches the column defaults: every opt-out email is on.
func DefaultNotificationPreferences() *NotificationPreferences {
	return &NotificationPreferences{
		EmailOnAnnouncement:   true,
		EmailOnSupportReply:   true,
		EmailOnSupportMessage: true,
	}
}

// ChangeNotificationPreferencesRequest carries optional flags for a partial update; nil flags are left unchanged.
type ChangeNotificationPreferencesRequest struct {
	UserID                *string `json:"-"`
	EmailOnAnnouncement   *bool   `json:"email_on_announcement"`
	EmailOnSupportReply   *bool   `json:"email_on_support_reply"`
	EmailOnSupportMessage *bool   `json:"email_on_support_message"`
}

// Validate rejects a request that changes nothing.
func (req *ChangeNotificationPreferencesRequest) Validate() error {
	if req.EmailOnAnnouncement == nil && req.EmailOnSupportReply == nil && req.EmailOnSupportMessage == nil {
		return ErrNoPreferencesProvided
	}
	return nil
}
