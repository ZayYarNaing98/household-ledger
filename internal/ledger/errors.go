package ledger

import (
	"errors"
	"fmt"
)

// Sentinel errors. Callers compare with errors.Is; the HTTP layer maps each
// to a status code.
var (
	// ErrNotFound means the record does not exist in the caller's household.
	// A record in another household is reported the same way, so callers
	// cannot discover that it exists.
	ErrNotFound = errors.New("not found")
	// ErrForbidden means the record exists in the caller's household but the
	// caller may not change it.
	ErrForbidden = errors.New("forbidden")
	// ErrUnauthorized means no valid credentials were given.
	ErrUnauthorized = errors.New("unauthorized")
	// ErrUsernameTaken means another member already uses the username.
	ErrUsernameTaken = errors.New("username taken")
)

// ValidationError reports bad input for one field.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

func invalid(field, format string, args ...any) error {
	return &ValidationError{Field: field, Message: fmt.Sprintf(format, args...)}
}
