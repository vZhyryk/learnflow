package activitydomain

import "errors"

var (
	// ErrInvalidEventType is returned when the event type is not in the allowed list.
	ErrInvalidEventType = errors.New("invalid activity event type")
	// ErrInvalidResourceType is returned when the resource type is not in the allowed list.
	ErrInvalidResourceType = errors.New("invalid activity resource type")
	// ErrResourceIDRequired is returned when an entry has no resource id.
	ErrResourceIDRequired = errors.New("activity resource id is required")
	// ErrInvalidMetadata is returned when the metadata is not valid JSON.
	ErrInvalidMetadata = errors.New("activity metadata is not valid json")
)
