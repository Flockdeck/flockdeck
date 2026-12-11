//go:build unix

package files

import "syscall"

// openNoWait opens a FIFO without waiting for its other end, so what was
// opened can be looked at and refused. A plain file reads as it would without.
const openNoWait = syscall.O_NONBLOCK
