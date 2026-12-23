package mal

import (
	"errors"
	"time"
)

// None of this package's errors contain a username or a request URL, so they are
// safe to log.

var (
	ErrUserNotFound = errors.New("MAL user not found")
	ErrListPrivate  = errors.New("MAL list is private")

	// errNotFound is any 404. Callers turn it into an error that says what is missing.
	errNotFound = errors.New("not found on MAL")
)

// UnavailableError means MAL gave no usable answer, or that calls are stopped.
type UnavailableError struct {
	RetryAfter time.Duration
}

func (*UnavailableError) Error() string { return "MAL is unavailable" }

// BusyError means too many visitors are waiting already.
type BusyError struct {
	RetryAfter time.Duration
}

func (*BusyError) Error() string { return "too many requests are waiting for MAL" }
