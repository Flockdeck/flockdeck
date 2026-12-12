package selfupdate

import "golang.org/x/sys/unix"

// exchange swaps the folders at a and b in one step, or fails having changed
// nothing.
var exchange = func(a, b string) error { return unix.RenamexNp(a, b, unix.RENAME_SWAP) }
