package activitydomain

import (
	"encoding/json"
	"fmt"
	"slices"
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

var eventTypes = []EventType{EventTypeCreate, EventTypeCancel, EventTypeComplete, EventTypeUpdate}

// EventTypes returns every allowed event type.
func EventTypes() []EventType { return slices.Clone(eventTypes) }

// IsValid reports whether the event type is in the allowed list.
func (e EventType) IsValid() bool { return slices.Contains(eventTypes, e) }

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

var resourceTypes = []ResourceType{ResourceTypeBooking, ResourceTypePayment, ResourceTypeArticle, ResourceTypeContent, ResourceTypeCourse}

// ResourceTypes returns every allowed resource type.
func ResourceTypes() []ResourceType { return slices.Clone(resourceTypes) }

// IsValid reports whether the resource type is in the allowed list.
func (r ResourceType) IsValid() bool { return slices.Contains(resourceTypes, r) }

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
