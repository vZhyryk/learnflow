package events

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"time"
)

// Field is one required payload field: its name and whether its value is valid.
type Field struct {
	Name    string
	Value   string
	IsValid func() bool
}

// TokenPayload carries a one-time token link email (verification, reset, recovery, email change).
type TokenPayload struct {
	UserID    string    `json:"user_id"`
	Email     string    `json:"email"`
	RawToken  string    `json:"raw_token"`
	UserName  string    `json:"user_name"`
	ExpiresAt time.Time `json:"expires_at"`
}

// RequiredFields lists the fields that must be valid before the email is sent.
func (p TokenPayload) RequiredFields() []Field {
	return []Field{
		{Name: "UserID", IsValid: func() bool { return p.UserID != "" }},
		{Name: "Email", IsValid: func() bool { return p.Email != "" }},
		{Name: "RawToken", IsValid: func() bool { return p.RawToken != "" }},
		{Name: "UserName", IsValid: func() bool { return p.UserName != "" }},
		{Name: "ExpiresAt", IsValid: func() bool { return !p.ExpiresAt.IsZero() }},
	}
}

// GetIdempotencyKey returns the parts of the dedupe key: user and the token's SHA-256, never the raw token.
func (p TokenPayload) GetIdempotencyKey() []string {
	sum := sha256.Sum256([]byte(p.RawToken))
	return []string{p.UserID, hex.EncodeToString(sum[:])}
}

// GetEmail returns the recipient address.
func (p TokenPayload) GetEmail() string {
	return p.Email
}

// Redacted is what a failed delivery leaves in failed_jobs: the user and the token's SHA-256 instead of a usable token.
func (p TokenPayload) Redacted() any {
	sum := sha256.Sum256([]byte(p.RawToken))
	return map[string]any{"user_id": p.UserID, "expires_at": p.ExpiresAt, "token_sha256": hex.EncodeToString(sum[:])}
}

// RegistrationAttemptPayload carries data for a registration attempt event.
type RegistrationAttemptPayload struct {
	UserID   string `json:"user_id"`
	Email    string `json:"email"`
	UserName string `json:"user_name"`
}

// GetEmail returns the recipient address.
func (p RegistrationAttemptPayload) GetEmail() string {
	return p.Email
}

// RequiredFields lists the fields that must be valid before the email is sent.
func (p RegistrationAttemptPayload) RequiredFields() []Field {
	return []Field{
		{Name: "UserID", IsValid: func() bool { return p.UserID != "" }},
		{Name: "Email", IsValid: func() bool { return p.Email != "" }},
		{Name: "UserName", IsValid: func() bool { return p.UserName != "" }},
	}
}

// GetIdempotencyKey returns the parts of the dedupe key: the user only, so at most one warning is sent
// per user per 24h and repeated attempts cannot flood the victim's inbox.
func (p RegistrationAttemptPayload) GetIdempotencyKey() []string {
	return []string{p.UserID}
}

// AnnouncementPayload is the event payload emitted when an announcement is approved.
type AnnouncementPayload struct {
	AnnouncementID string `json:"announcement_id"`
}

// BookingCreatedPayload tells one party about a new booking.
// The recipient's own name is the first name; the other party's is the full name. Goal is sent to the consultant only.
type BookingCreatedPayload struct {
	RecipientID    string `json:"recipient_id"`
	BookingID      string `json:"booking_id"`
	ConsultantName string `json:"consultant_name"`
	ClientName     string `json:"client_name"`
	Start          string `json:"start"`
	Duration       string `json:"duration"`
	GoalType       string `json:"goal_type"`
	Goal           string `json:"goal,omitempty"`
	Email          string `json:"email"`
}

// GetIdempotencyKey returns the fields that identify a unique notification.
func (p BookingCreatedPayload) GetIdempotencyKey() []string {
	return []string{p.BookingID}
}

// GetEmail returns the recipient address.
func (p BookingCreatedPayload) GetEmail() string {
	return p.Email
}

// NotificationData is what the notifications table keeps of this email: the booking, no addresses or names.
func (p BookingCreatedPayload) NotificationData() map[string]any {
	return map[string]any{"booking_id": p.BookingID}
}

// RequiredFields lists the fields the worker validates before sending.
func (p BookingCreatedPayload) RequiredFields() []Field {
	return []Field{
		{Name: "RecipientID", IsValid: func() bool { return p.RecipientID != "" }},
		{Name: "BookingID", IsValid: func() bool { return p.BookingID != "" }},
		{Name: "ConsultantName", IsValid: func() bool { return p.ConsultantName != "" }},
		{Name: "ClientName", IsValid: func() bool { return p.ClientName != "" }},
		{Name: "Email", IsValid: func() bool { return p.Email != "" }},
		{Name: "Start", IsValid: func() bool { return p.Start != "" }},
		{Name: "Duration", IsValid: func() bool { return p.Duration != "" }},
		{Name: "GoalType", IsValid: func() bool { return p.GoalType != "" }},
	}
}

// PaymentCompletedPayload is the event payload emitted when a payment is completed.
type PaymentCompletedPayload struct {
	PaymentID   string `json:"payment_id"`
	UserID      string `json:"user_id"`
	AmountCents int64  `json:"amount_cents"`
}

// UserNotificationPayload carries an account status email (block, unblock, delete, restore); EventID makes each action unique.
type UserNotificationPayload struct {
	EventID  string `json:"event_id"`
	UserID   string `json:"user_id"`
	Email    string `json:"email"`
	UserName string `json:"user_name"`
}

// RequiredFields lists the fields that must be valid before the email is sent.
func (p UserNotificationPayload) RequiredFields() []Field {
	return []Field{
		{Name: "UserID", IsValid: func() bool { return p.UserID != "" }},
		{Name: "Email", IsValid: func() bool { return p.Email != "" }},
		{Name: "UserName", IsValid: func() bool { return p.UserName != "" }},
		{Name: "EventID", IsValid: func() bool { return p.EventID != "" }},
	}
}

// GetIdempotencyKey returns the parts of the dedupe key: user and event.
func (p UserNotificationPayload) GetIdempotencyKey() []string {
	return []string{p.UserID, p.EventID}
}

// GetEmail returns the recipient address.
func (p UserNotificationPayload) GetEmail() string {
	return p.Email
}

// GrantAccessPayload is the event payload of the email telling a user that an admin granted them access to an item.
type GrantAccessPayload struct {
	UserID   string `json:"user_id"`
	ItemName string `json:"item_name"`
	ItemID   string `json:"item_id"`
	ItemType string `json:"item_type"`
	UserName string `json:"user_name"`
	Email    string `json:"email"`
}

// RequiredFields lists the fields that must be set for the payload to be valid.
func (p GrantAccessPayload) RequiredFields() []Field {
	return []Field{
		{Name: "UserID", IsValid: func() bool { return p.UserID != "" }},
		{Name: "ItemID", IsValid: func() bool { return p.ItemID != "" }},
		{Name: "ItemType", IsValid: func() bool { return p.ItemType != "" }},
		{Name: "ItemName", IsValid: func() bool { return p.ItemName != "" }},
		{Name: "UserName", IsValid: func() bool { return p.UserName != "" }},
		{Name: "Email", IsValid: func() bool { return p.Email != "" }},
	}
}

// GetIdempotencyKey identifies one grant: the same user, item and item type are emailed once.
func (p GrantAccessPayload) GetIdempotencyKey() []string {
	return []string{p.UserID, p.ItemID, p.ItemType}
}

// GetEmail returns the recipient address.
func (p GrantAccessPayload) GetEmail() string {
	return p.Email
}

// BookingRescheduleChangedPayload tells the previous consultant that a client moved their booking to another consultant.
// ConsultantName is the recipient's first name, ClientName the client's full name.
type BookingRescheduleChangedPayload struct {
	RecipientID    string `json:"recipient_id"`
	BookingID      string `json:"booking_id"`
	ConsultantName string `json:"consultant_name"`
	ClientName     string `json:"client_name"`
	OldStart       string `json:"old_start"`
	Duration       string `json:"duration"`
	Email          string `json:"email"`
	RescheduledAt  string `json:"rescheduled_at"`
}

// GetIdempotencyKey identifies one reschedule: RescheduledAt tells apart two moves of the same booking within the dedupe window.
func (p BookingRescheduleChangedPayload) GetIdempotencyKey() []string {
	return []string{p.BookingID, p.RescheduledAt}
}

// GetEmail returns the recipient address.
func (p BookingRescheduleChangedPayload) GetEmail() string {
	return p.Email
}

// NotificationData is what the notifications table keeps of this email: the booking, no addresses or names.
func (p BookingRescheduleChangedPayload) NotificationData() map[string]any {
	return map[string]any{"booking_id": p.BookingID}
}

// RequiredFields lists the fields the worker validates before sending.
func (p BookingRescheduleChangedPayload) RequiredFields() []Field {
	return []Field{
		{Name: "RecipientID", IsValid: func() bool { return p.RecipientID != "" }},
		{Name: "BookingID", IsValid: func() bool { return p.BookingID != "" }},
		{Name: "ConsultantName", IsValid: func() bool { return p.ConsultantName != "" }},
		{Name: "ClientName", IsValid: func() bool { return p.ClientName != "" }},
		{Name: "Email", IsValid: func() bool { return p.Email != "" }},
		{Name: "OldStart", IsValid: func() bool { return p.OldStart != "" }},
		{Name: "Duration", IsValid: func() bool { return p.Duration != "" }},
	}
}

// BookingRescheduleAdminPayload tells the consultant that a client rescheduled a booking into their calendar.
// ConsultantName is the recipient's first name, ClientName the client's full name.
type BookingRescheduleAdminPayload struct {
	RecipientID    string `json:"recipient_id"`
	BookingID      string `json:"booking_id"`
	ConsultantName string `json:"consultant_name"`
	ClientName     string `json:"client_name"`
	OldStart       string `json:"old_start"`
	NewStart       string `json:"new_start"`
	Duration       string `json:"duration"`
	Email          string `json:"email"`
	RescheduledAt  string `json:"rescheduled_at"`
}

// GetIdempotencyKey identifies one reschedule: RescheduledAt tells apart two moves of the same booking within the dedupe window.
func (p BookingRescheduleAdminPayload) GetIdempotencyKey() []string {
	return []string{p.BookingID, p.RescheduledAt}
}

// GetEmail returns the recipient address.
func (p BookingRescheduleAdminPayload) GetEmail() string {
	return p.Email
}

// NotificationData is what the notifications table keeps of this email: the booking, no addresses or names.
func (p BookingRescheduleAdminPayload) NotificationData() map[string]any {
	return map[string]any{"booking_id": p.BookingID}
}

// RequiredFields lists the fields the worker validates before sending.
func (p BookingRescheduleAdminPayload) RequiredFields() []Field {
	return []Field{
		{Name: "RecipientID", IsValid: func() bool { return p.RecipientID != "" }},
		{Name: "BookingID", IsValid: func() bool { return p.BookingID != "" }},
		{Name: "ConsultantName", IsValid: func() bool { return p.ConsultantName != "" }},
		{Name: "ClientName", IsValid: func() bool { return p.ClientName != "" }},
		{Name: "Email", IsValid: func() bool { return p.Email != "" }},
		{Name: "OldStart", IsValid: func() bool { return p.OldStart != "" }},
		{Name: "NewStart", IsValid: func() bool { return p.NewStart != "" }},
		{Name: "Duration", IsValid: func() bool { return p.Duration != "" }},
	}
}

// BookingRescheduleUserPayload tells the client that their booking was rescheduled.
// ClientName is the recipient's first name, ConsultantName the consultant's full name.
type BookingRescheduleUserPayload struct {
	RecipientID    string `json:"recipient_id"`
	BookingID      string `json:"booking_id"`
	ConsultantName string `json:"consultant_name"`
	ClientName     string `json:"client_name"`
	OldStart       string `json:"old_start"`
	NewStart       string `json:"new_start"`
	Duration       string `json:"duration"`
	Email          string `json:"email"`
	RescheduledAt  string `json:"rescheduled_at"`
}

// GetIdempotencyKey identifies one reschedule: RescheduledAt tells apart two moves of the same booking within the dedupe window.
func (p BookingRescheduleUserPayload) GetIdempotencyKey() []string {
	return []string{p.BookingID, p.RescheduledAt}
}

// GetEmail returns the recipient address.
func (p BookingRescheduleUserPayload) GetEmail() string {
	return p.Email
}

// NotificationData is what the notifications table keeps of this email: the booking, no addresses or names.
func (p BookingRescheduleUserPayload) NotificationData() map[string]any {
	return map[string]any{"booking_id": p.BookingID}
}

// RequiredFields lists the fields the worker validates before sending.
func (p BookingRescheduleUserPayload) RequiredFields() []Field {
	return []Field{
		{Name: "RecipientID", IsValid: func() bool { return p.RecipientID != "" }},
		{Name: "BookingID", IsValid: func() bool { return p.BookingID != "" }},
		{Name: "ConsultantName", IsValid: func() bool { return p.ConsultantName != "" }},
		{Name: "ClientName", IsValid: func() bool { return p.ClientName != "" }},
		{Name: "Email", IsValid: func() bool { return p.Email != "" }},
		{Name: "OldStart", IsValid: func() bool { return p.OldStart != "" }},
		{Name: "NewStart", IsValid: func() bool { return p.NewStart != "" }},
		{Name: "Duration", IsValid: func() bool { return p.Duration != "" }},
	}
}

// BookingReminderPayload reminds one party of a confirmed consultation HoursBefore hours ahead.
// The recipient's own name is the first name; the other party's is the full name.
type BookingReminderPayload struct {
	RecipientID    string `json:"recipient_id"`
	BookingID      string `json:"booking_id"`
	ConsultantName string `json:"consultant_name"`
	ClientName     string `json:"client_name"`
	Start          string `json:"start"`
	Duration       string `json:"duration"`
	HoursBefore    int    `json:"hours_before"`
	Email          string `json:"email"`
}

// GetIdempotencyKey returns the fields that identify a unique reminder: Start changes when the booking is moved, so the
// reminders of the new time are not dropped as duplicates of the old ones.
func (p BookingReminderPayload) GetIdempotencyKey() []string {
	return []string{p.BookingID, p.RecipientID, strconv.Itoa(p.HoursBefore), p.Start}
}

// GetEmail returns the recipient address.
func (p BookingReminderPayload) GetEmail() string {
	return p.Email
}

// NotificationData is what the notifications table keeps of this email: the booking, no addresses or names.
func (p BookingReminderPayload) NotificationData() map[string]any {
	return map[string]any{"booking_id": p.BookingID}
}

// RequiredFields lists the fields the worker validates before sending.
func (p BookingReminderPayload) RequiredFields() []Field {
	return []Field{
		{Name: "RecipientID", IsValid: func() bool { return p.RecipientID != "" }},
		{Name: "BookingID", IsValid: func() bool { return p.BookingID != "" }},
		{Name: "ConsultantName", IsValid: func() bool { return p.ConsultantName != "" }},
		{Name: "ClientName", IsValid: func() bool { return p.ClientName != "" }},
		{Name: "Email", IsValid: func() bool { return p.Email != "" }},
		{Name: "Start", IsValid: func() bool { return p.Start != "" }},
		{Name: "Duration", IsValid: func() bool { return p.Duration != "" }},
		{Name: "HoursBefore", IsValid: func() bool { return p.HoursBefore > 0 }},
	}
}

// FailedJobDigestPayload tells one admin how many jobs reached the dead-letter queue since the previous digest;
// BatchID (the alerted_at of the reported rows) lets the email worker attach the details as a CSV file.
type FailedJobDigestPayload struct {
	RecipientID string `json:"recipient_id"`
	AdminName   string `json:"admin_name"`
	Email       string `json:"email"`
	BatchID     string `json:"batch_id"`
	Total       int    `json:"total"`
	Summary     string `json:"summary"`
}

// GetIdempotencyKey returns the fields that identify a unique digest: one per admin and batch.
func (p FailedJobDigestPayload) GetIdempotencyKey() []string {
	return []string{p.RecipientID, p.BatchID}
}

// GetEmail returns the recipient address.
func (p FailedJobDigestPayload) GetEmail() string {
	return p.Email
}

// NotificationData is what the notifications table keeps of this email: no addresses, names or error texts.
func (p FailedJobDigestPayload) NotificationData() map[string]any {
	return map[string]any{"batch_id": p.BatchID, "total": p.Total}
}

// RequiredFields lists the fields the worker validates before sending.
func (p FailedJobDigestPayload) RequiredFields() []Field {
	return []Field{
		{Name: "RecipientID", IsValid: func() bool { return p.RecipientID != "" }},
		{Name: "AdminName", IsValid: func() bool { return p.AdminName != "" }},
		{Name: "Email", IsValid: func() bool { return p.Email != "" }},
		{Name: "BatchID", IsValid: func() bool { return p.BatchID != "" }},
		{Name: "Total", IsValid: func() bool { return p.Total > 0 }},
		{Name: "Summary", IsValid: func() bool { return p.Summary != "" }},
	}
}

// FailedJobCriticalPayload tells one admin at once about a critical problem: a worker panic or a burst of failed jobs.
type FailedJobCriticalPayload struct {
	RecipientID string `json:"recipient_id"`
	AdminName   string `json:"admin_name"`
	Email       string `json:"email"`
	Reason      string `json:"reason"`
	Detail      string `json:"detail"`
	OccurredAt  string `json:"occurred_at"`
}

// GetIdempotencyKey returns the fields that identify a unique alert: admin, reason, detail and time.
func (p FailedJobCriticalPayload) GetIdempotencyKey() []string {
	return []string{p.RecipientID, p.Reason, p.Detail, p.OccurredAt}
}

// GetEmail returns the recipient address.
func (p FailedJobCriticalPayload) GetEmail() string {
	return p.Email
}

// NotificationData is what the notifications table keeps of this email: the reason only.
func (p FailedJobCriticalPayload) NotificationData() map[string]any {
	return map[string]any{"reason": p.Reason}
}

// RequiredFields lists the fields the worker validates before sending.
func (p FailedJobCriticalPayload) RequiredFields() []Field {
	return []Field{
		{Name: "RecipientID", IsValid: func() bool { return p.RecipientID != "" }},
		{Name: "AdminName", IsValid: func() bool { return p.AdminName != "" }},
		{Name: "Email", IsValid: func() bool { return p.Email != "" }},
		{Name: "Reason", IsValid: func() bool { return p.Reason != "" }},
		{Name: "Detail", IsValid: func() bool { return p.Detail != "" }},
		{Name: "OccurredAt", IsValid: func() bool { return p.OccurredAt != "" }},
	}
}

// BookingCancelPayload tells one party that a booking was cancelled by the other.
// The recipient's own name is the first name; the other party's is the full name.
type BookingCancelPayload struct {
	RecipientID    string `json:"recipient_id"`
	BookingID      string `json:"booking_id"`
	ConsultantName string `json:"consultant_name"`
	ClientName     string `json:"client_name"`
	Start          string `json:"start"`
	Duration       string `json:"duration"`
	Email          string `json:"email"`
}

// GetIdempotencyKey returns the fields that identify a unique notification.
func (p BookingCancelPayload) GetIdempotencyKey() []string {
	return []string{p.BookingID}
}

// GetEmail returns the recipient address.
func (p BookingCancelPayload) GetEmail() string {
	return p.Email
}

// NotificationData is what the notifications table keeps of this email: the booking, no addresses or names.
func (p BookingCancelPayload) NotificationData() map[string]any {
	return map[string]any{"booking_id": p.BookingID}
}

// RequiredFields lists the fields the worker validates before sending.
func (p BookingCancelPayload) RequiredFields() []Field {
	return []Field{
		{Name: "RecipientID", IsValid: func() bool { return p.RecipientID != "" }},
		{Name: "BookingID", IsValid: func() bool { return p.BookingID != "" }},
		{Name: "ConsultantName", IsValid: func() bool { return p.ConsultantName != "" }},
		{Name: "ClientName", IsValid: func() bool { return p.ClientName != "" }},
		{Name: "Email", IsValid: func() bool { return p.Email != "" }},
		{Name: "Start", IsValid: func() bool { return p.Start != "" }},
		{Name: "Duration", IsValid: func() bool { return p.Duration != "" }},
	}
}

// SupportUnreadPayload tells one recipient about messages of a support chat left unread. MessageID is the oldest
// of the batch, so a later batch of the same chat is a new email.
type SupportUnreadPayload struct {
	RecipientID string `json:"recipient_id"`
	ChatID      string `json:"chat_id"`
	MessageID   string `json:"message_id"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	Count       int    `json:"count"`
}

// GetIdempotencyKey returns the fields that identify a unique batch for a recipient.
func (p SupportUnreadPayload) GetIdempotencyKey() []string {
	return []string{p.ChatID, p.MessageID, p.RecipientID}
}

// GetEmail returns the recipient's address.
func (p SupportUnreadPayload) GetEmail() string { return p.Email }

// NotificationData is what the notification row keeps of the payload.
func (p SupportUnreadPayload) NotificationData() map[string]any {
	return map[string]any{"chat_id": p.ChatID, "message_id": p.MessageID}
}

// RequiredFields lists the fields the worker validates before sending.
func (p SupportUnreadPayload) RequiredFields() []Field {
	return []Field{
		{Name: "RecipientID", IsValid: func() bool { return p.RecipientID != "" }},
		{Name: "ChatID", IsValid: func() bool { return p.ChatID != "" }},
		{Name: "MessageID", IsValid: func() bool { return p.MessageID != "" }},
		{Name: "Name", IsValid: func() bool { return p.Name != "" }},
		{Name: "Email", IsValid: func() bool { return p.Email != "" }},
		{Name: "Count", IsValid: func() bool { return p.Count > 0 }},
	}
}
