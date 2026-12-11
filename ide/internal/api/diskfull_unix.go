//go:build !windows

package api

import (
	"errors"
	"syscall"
)

// errDiskFull is the error a write the disk had no room for fails with.
var errDiskFull error = syscall.ENOSPC

// diskFull reports whether err is a write the disk, or the user's quota on
// it, had no room for.
func diskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}
