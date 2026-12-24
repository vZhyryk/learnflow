package progressdomain

import "errors"

var (
	// ErrInvalidContentID is returned when the content item id is not a UUID.
	ErrInvalidContentID = errors.New("content item id must be a valid uuid")
	// ErrInvalidUserID is returned when the user id is not a UUID.
	ErrInvalidUserID = errors.New("user id must be a valid uuid")
	// ErrInvalidSlug is returned when the course slug is empty.
	ErrInvalidSlug = errors.New("course slug is required")
	// ErrContentNotFound is returned when the content item does not exist or is not published.
	ErrContentNotFound = errors.New("content item not found")
	// ErrCourseNotFound is returned when the course does not exist or the user has no access to it.
	ErrCourseNotFound = errors.New("course not found")
	// ErrUserNotFound is returned when the user does not exist.
	ErrUserNotFound = errors.New("user not found")
	// ErrNoAccess is returned when the user has no access to the content item.
	ErrNoAccess = errors.New("no access to this content item")
)
