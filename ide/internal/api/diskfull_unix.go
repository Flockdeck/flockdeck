//go:build !windows

package api

import (
	"errors"
	"syscall"
)

// ErrDiskFull, ErrReadOnly and ErrInUse are the errors the system fails a
// write with when the disk has no room, when it takes no writes at all, and
// when another program holds the file.
var (
	ErrDiskFull error = syscall.ENOSPC
	ErrReadOnly error = syscall.EROFS
	ErrInUse    error = syscall.EBUSY
)

// InUse reports whether err is a file or mount the system holds busy.
func InUse(err error) bool { return errors.Is(err, syscall.EBUSY) || errors.Is(err, syscall.ETXTBSY) }

// DiskFull reports whether err is a write the disk, or the user's quota on
// it, had no room for.
func DiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

// ReadOnly reports whether err is a write to a disk that takes none, such as
// one the system made read-only after finding it damaged.
func ReadOnly(err error) bool { return errors.Is(err, syscall.EROFS) }
