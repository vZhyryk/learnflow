package worker

import (
	"learnflow_backend/internal/events"
)

// NewEmailUserBlockWorker returns an EmailWorker that notifies a user their account was blocked.
func NewEmailUserBlockWorker(deps EmailDeps) *EmailWorker[events.UserNotificationPayload] {
	return NewEmailWorker(deps, Config[events.UserNotificationPayload]{
		EventType:       string(events.EventUserBlocked),
		AggregationType: string(events.AggregationTypeUser),
		Name:            "email_user_block",
		Schema:          "email_user_block.html",
		SchemaFields:    userNotificationFields(),
	})
}

// NewEmailUserUnBlockWorker returns an EmailWorker that notifies a user their account was unblocked.
func NewEmailUserUnBlockWorker(deps EmailDeps) *EmailWorker[events.UserNotificationPayload] {
	return NewEmailWorker(deps, Config[events.UserNotificationPayload]{
		EventType:       string(events.EventUserUnBlocked),
		AggregationType: string(events.AggregationTypeUser),
		Name:            "email_user_unblock",
		Schema:          "email_user_unblock.html",
		SchemaFields:    userNotificationFields(),
	})
}

// NewEmailUserDeleteWorker returns an EmailWorker that notifies a user their account was deleted.
func NewEmailUserDeleteWorker(deps EmailDeps) *EmailWorker[events.UserNotificationPayload] {
	return NewEmailWorker(deps, Config[events.UserNotificationPayload]{
		EventType:       string(events.EventUserDeleted),
		AggregationType: string(events.AggregationTypeUser),
		Name:            "email_user_delete",
		Schema:          "email_user_delete.html",
		SchemaFields:    userNotificationFields(),
	})
}

// NewEmailUserRestoreWorker returns an EmailWorker that notifies a user their account was restored.
func NewEmailUserRestoreWorker(deps EmailDeps) *EmailWorker[events.UserNotificationPayload] {
	return NewEmailWorker(deps, Config[events.UserNotificationPayload]{
		EventType:       string(events.EventUserRestored),
		AggregationType: string(events.AggregationTypeUser),
		Name:            "email_user_restore",
		Schema:          "email_user_restore.html",
		SchemaFields:    userNotificationFields(),
	})
}

// NewEmailGrantAccessWorker returns an EmailWorker configured to handle access-granted events.
func NewEmailGrantAccessWorker(deps EmailDeps) *EmailWorker[events.GrantAccessPayload] {
	return NewEmailWorker(deps, Config[events.GrantAccessPayload]{
		EventType:       string(events.EventGrantAccess),
		AggregationType: string(events.AggregationTypeUser),
		Name:            "email_grant_access",
		Schema:          "email_grant_access.html",
		SchemaFields: []SchemaField[events.GrantAccessPayload]{
			{Name: "name", Value: func(p events.GrantAccessPayload, _ string) string { return p.UserName }},
			{Name: "item_name", Value: func(p events.GrantAccessPayload, _ string) string { return p.ItemName }},
			{Name: "item_type", Value: func(p events.GrantAccessPayload, _ string) string { return p.ItemType }},
		},
	})
}
