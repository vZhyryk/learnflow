package admindomain

import "errors"

// Announcement validation and lookup errors.
var (
	ErrInvalidID         = errors.New("invalid id")
	ErrInvalidGetType    = errors.New("invalid get type")
	ErrInvalidBody       = errors.New("invalid body")
	ErrInvalidTitle      = errors.New("invalid title")
	ErrInvalidEntityID   = errors.New("invalid entity ID")
	ErrInvalidChannel    = errors.New("invalid channel")
	ErrInvalidEntityType = errors.New("invalid entity type")
	ErrInvalidExpiresAt  = errors.New("invalid expired at")

	ErrEntityDataMisMatch   = errors.New("entity data mismatch")
	ErrAnnouncementNotFound = errors.New("announcement not found")
	ErrEmailTaken           = errors.New("another account uses this email")
	ErrAnnouncementApproved = errors.New("announcement already approved")

	ErrUserNotFound        = errors.New("user not found")
	ErrForbiddenUserAction = errors.New("action on this user is not allowed")
	ErrInvalidUserState    = errors.New("user is not in a valid state for this action")
	// ErrBlocklistUnavailable is returned when the Redis blocklist cannot be updated; the DB change is rolled back.
	ErrBlocklistUnavailable = errors.New("blocklist unavailable")

	ErrInvalidItemID   = errors.New("invalid item ID")
	ErrItemNotFound    = errors.New("item not found")
	ErrInvalidItemType = errors.New("invalid item type")

	ErrAccessAlreadyGranted = errors.New("access already granted")
)
