package activitydomain

import (
	"encoding/json"
	"fmt"
	"time"
)

// EventType is the kind of action recorded in the activity log.
type EventType string

// Allowed event types; mirrored by activity_log_event_type_check.
const (
	EventTypeCreate   EventType = "create"
	EventTypeCancel   EventType = "cancel"
	EventTypeComplete EventType = "complete"
	EventTypeUpdate   EventType = "update"
)

var eventTypeRegister = map[EventType]struct{}{
	EventTypeCreate:   {},
	EventTypeCancel:   {},
	EventTypeComplete: {},
	EventTypeUpdate:   {},
}

// IsValid reports whether the event type is in the allowed list.
func (e EventType) IsValid() bool {
	_, exists := eventTypeRegister[e]
	return exists
}

// ResourceType is the kind of resource an activity entry refers to.
type ResourceType string

// Allowed resource types; mirrored by activity_log_resource_type_check.
const (
	ResourceTypeBooking ResourceType = "booking"
	ResourceTypePayment ResourceType = "payment"
	ResourceTypeArticle ResourceType = "article"
	ResourceTypeContent ResourceType = "content"
	ResourceTypeCourse  ResourceType = "course"
)

var resourceTypeRegister = map[ResourceType]struct{}{
	ResourceTypeBooking: {},
	ResourceTypePayment: {},
	ResourceTypeArticle: {},
	ResourceTypeContent: {},
	ResourceTypeCourse:  {},
}

// IsValid reports whether the resource type is in the allowed list.
func (r ResourceType) IsValid() bool {
	_, exists := resourceTypeRegister[r]
	return exists
}

// ActivityLog is one row of the activity_log table.
type ActivityLog struct {
	ID           string          `json:"id"`
	UserID       *string         `json:"user_id"`
	EventType    EventType       `json:"event_type"`
	ResourceType ResourceType    `json:"resource_type"`
	ResourceID   string          `json:"resource_id"`
	MetadataJSON json.RawMessage `json:"metadata_json,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
}

// Validate checks the entry before it is written.
func (a *ActivityLog) Validate() error {
	if !a.EventType.IsValid() {
		return fmt.Errorf("%w: %q", ErrInvalidEventType, a.EventType)
	}
	if !a.ResourceType.IsValid() {
		return fmt.Errorf("%w: %q", ErrInvalidResourceType, a.ResourceType)
	}
	if a.ResourceID == "" {
		return ErrResourceIDRequired
	}
	if len(a.MetadataJSON) > 0 && !json.Valid(a.MetadataJSON) {
		return ErrInvalidMetadata
	}
	return nil
}
