package store

import (
	"errors"
)

// ErrStartLocked is TryLockStart's answer while another launch holds the lock.
var ErrStartLocked = errors.New("another flockdeck is starting")
