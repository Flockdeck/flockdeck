package api

import (
	"errors"
	"syscall"
)

// Windows' own codes for a disk with no room left, and for one that takes no
// writes.
const (
	errorWriteProtect   syscall.Errno = 19
	errorSharing        syscall.Errno = 32
	errorLock           syscall.Errno = 33
	errorHandleDiskFull syscall.Errno = 39
	errorDiskFull       syscall.Errno = 112
)

// ErrDiskFull, ErrReadOnly and ErrInUse are the errors the system fails a
// write with when the disk has no room, when it takes no writes at all, and
// when another program holds the file.
var (
	ErrDiskFull error = errorDiskFull
	ErrReadOnly error = errorWriteProtect
	ErrInUse    error = errorSharing
)

// InUse reports whether err is a file another program holds open, which
// Windows does not let anything else change or remove.
func InUse(err error) bool { return errors.Is(err, errorSharing) || errors.Is(err, errorLock) }

// DiskFull reports whether err is a write the disk had no room for.
func DiskFull(err error) bool {
	return errors.Is(err, errorDiskFull) || errors.Is(err, errorHandleDiskFull)
}

// ReadOnly reports whether err is a write to a disk that takes none.
func ReadOnly(err error) bool { return errors.Is(err, errorWriteProtect) }
