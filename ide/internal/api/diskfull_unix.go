//go:build !windows

package api

import (
	"errors"
	"syscall"
)

// ErrDiskFull and ErrReadOnly are the errors the system fails a write with
// when the disk has no room, and when it takes no writes at all.
var (
	ErrDiskFull error = syscall.ENOSPC
	ErrReadOnly error = syscall.EROFS
)

// DiskFull reports whether err is a write the disk, or the user's quota on
// it, had no room for.
func DiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

// ReadOnly reports whether err is a write to a disk that takes none, such as
// one the system made read-only after finding it damaged.
func ReadOnly(err error) bool { return errors.Is(err, syscall.EROFS) }
