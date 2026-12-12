package gitx

import "syscall"

// noMemoryErrors are the errors creating a process fails with when there is
// no memory for it: ERROR_COMMITMENT_LIMIT, the paging file being full,
// ERROR_NOT_ENOUGH_MEMORY and ERROR_OUTOFMEMORY.
var noMemoryErrors = []error{syscall.Errno(1455), syscall.Errno(8), syscall.Errno(14)}
