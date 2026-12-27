package authdomain

import (
	"errors"
	"time"
)

var (
	// ErrUserNotFound is returned when no user matches the lookup criteria.
	ErrUserNotFound = errors.New("user not found")
	// ErrUserAlreadyExists is returned when registering with an email already in use.
	ErrUserAlreadyExists = errors.New("user already exists")
	// ErrAccountBlocked is returned when the account has been suspended.
	ErrAccountBlocked = errors.New("account is blocked")

	// ErrAccountDeleted is returned when the account has been soft-deleted.
	ErrAccountDeleted = errors.New("account is deleted")

	// ErrAccountLocked is returned by change-password and change-email while the login lockout is active (login itself answers ErrInvalidCredentials).
	ErrAccountLocked = errors.New("account is temporarily locked")
	// ErrInvalidCredentials is returned on wrong email or password.
	ErrInvalidCredentials = errors.New("invalid email or password")
	// ErrEmailNotVerified is returned when the account email has not been confirmed.
	ErrEmailNotVerified = errors.New("email not verified")

	// ErrForbidden is returned when the caller lacks permission to perform the operation.
	ErrForbidden = errors.New("forbidden")

	// ErrInvalidToken is returned when a single-use token cannot be found or has an invalid signature.
	ErrInvalidToken = errors.New("invalid token")
	// ErrTokenExpired is returned when a single-use or access token has passed its expiry time.
	ErrTokenExpired = errors.New("token expired")
	// ErrTokenUsed is returned when a single-use token has already been consumed.
	ErrTokenUsed = errors.New("token already used")

	// ErrInvalidCredentialFormat is returned when email or password does not meet format requirements.
	ErrInvalidCredentialFormat = errors.New("invalid credential format")

	// ErrSessionNotFound is returned when no session matches the lookup criteria.
	ErrSessionNotFound = errors.New("session not found")
	// ErrSessionRevoked is returned when the session was explicitly revoked.
	ErrSessionRevoked = errors.New("session has been revoked")
	// ErrSessionExpired is returned when the session has passed its expiry time.
	ErrSessionExpired = errors.New("session expired")

	// ErrWrongPassword is returned when the supplied current password does not match.
	ErrWrongPassword = errors.New("wrong current password")
	// ErrSamePassword is returned when the new password is identical to the current one.
	ErrSamePassword = errors.New("new password must differ from current")

	// ErrEmailAlreadyInUse is returned when the requested new email is taken by another account.
	ErrEmailAlreadyInUse = errors.New("email is already in use")

	// ErrInvalidAccountState is returned when the account is in an unexpected state.
	ErrInvalidAccountState = errors.New("invalid account state")

	// ErrInvalidCountryCode is returned when country is not a valid ISO 3166-1 alpha-2 code.
	ErrInvalidCountryCode = errors.New("invalid country code")
	// ErrInvalidGender is returned when gender is not one of the allowed values.
	ErrInvalidGender = errors.New("invalid gender")
	// ErrInvalidDateOfBirth is returned when date of birth is malformed, in the future, or before 1900.
	ErrInvalidDateOfBirth = errors.New("invalid date of birth")
	// ErrInvalidUILanguage is returned when UI language is not a supported language code.
	ErrInvalidUILanguage = errors.New("invalid UI language")
	// ErrInvalidFirstName is returned when first name exceeds 100 characters.
	ErrInvalidFirstName = errors.New("invalid first name")
	// ErrInvalidLastName is returned when last name exceeds 100 characters.
	ErrInvalidLastName = errors.New("invalid last name")
	// ErrInvalidPhoneNumber is returned when phone number exceeds 20 characters.
	ErrInvalidPhoneNumber = errors.New("invalid phone number")
	// ErrInvalidCity is returned when city exceeds 100 characters.
	ErrInvalidCity = errors.New("invalid city")
	// ErrInvalidAvatarURL is returned when avatar URL is not a valid HTTPS URL.
	ErrInvalidAvatarURL = errors.New("invalid avatar URL")
	// ErrInvalidTimezone is returned when timezone is not a valid IANA name.
	ErrInvalidTimezone = errors.New("invalid timezone")
	// ErrInvalidBio is returned when bio exceeds 500 characters.
	ErrInvalidBio = errors.New("invalid bio")
	// ErrBlocklistUnavailable is returned when the Redis blocklist cannot be updated; the DB change is rolled back.
	ErrBlocklistUnavailable = errors.New("blocklist unavailable")
	// ErrRequestInProgress is returned when a row-level lock (FOR UPDATE NOWAIT) is held by a concurrent request.
	ErrRequestInProgress = errors.New("another request for this resource is in progress")
	// ErrDeletedByAdmin is returned when account recovery is requested for an account an admin deleted.
	ErrDeletedByAdmin = errors.New("account deleted by admin")
)

// ErrAccountLockedError carries the unlock time when a brute-force lockout is in effect.
type ErrAccountLockedError struct {
	LockedUntil time.Time
}

// Error implements the error interface.
func (e *ErrAccountLockedError) Error() string { return "account locked" }

// Is reports whether ErrAccountLockedError matches ErrAccountLocked.
func (e *ErrAccountLockedError) Is(target error) bool {
	return target == ErrAccountLocked
}
