package api

import (
	"errors"
	"syscall"
)

// Windows' own codes for a disk with no room left, and for one that takes no
// writes.
const (
	errorWriteProtect   syscall.Errno = 19
	errorHandleDiskFull syscall.Errno = 39
	errorDiskFull       syscall.Errno = 112
)

// ErrDiskFull and ErrReadOnly are the errors the system fails a write with
// when the disk has no room, and when it takes no writes at all.
var (
	ErrDiskFull error = errorDiskFull
	ErrReadOnly error = errorWriteProtect
)

// DiskFull reports whether err is a write the disk had no room for.
func DiskFull(err error) bool {
	return errors.Is(err, errorDiskFull) || errors.Is(err, errorHandleDiskFull)
}

// ReadOnly reports whether err is a write to a disk that takes none.
func ReadOnly(err error) bool { return errors.Is(err, errorWriteProtect) }
