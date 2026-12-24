package notificationsdomain

import "errors"

// ErrNotificationNotFound is returned when the user has no in-app notification with that id.
var ErrNotificationNotFound = errors.New("notification not found")
