//go:build !windows

package gitx

import "syscall"

// noMemoryErrors are the errors starting a process fails with when there is
// no memory for it.
var noMemoryErrors = []error{syscall.ENOMEM, syscall.EAGAIN}
