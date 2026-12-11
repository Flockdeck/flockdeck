package api

import (
	"errors"
	"syscall"
)

// Windows' own codes for a disk with no room left.
const (
	errorHandleDiskFull syscall.Errno = 39
	errorDiskFull       syscall.Errno = 112
)

// errDiskFull is the error a write the disk had no room for fails with.
var errDiskFull error = errorDiskFull

// diskFull reports whether err is a write the disk had no room for.
func diskFull(err error) bool {
	return errors.Is(err, errorDiskFull) || errors.Is(err, errorHandleDiskFull)
}
