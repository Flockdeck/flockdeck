//go:build !windows

package heldfile

// Is reports whether err may be a change refused because another program
// has the file open: nowhere but Windows refuses one for that.
func Is(error) bool { return false }

// SharingViolation reports whether a failed open means another program has
// the file open now: nowhere but Windows refuses an open for that.
func SharingViolation(error) bool { return false }

// Hold is Windows' only: elsewhere an open file stands in the way of no
// change.
func Hold(string) (release func(), err error) { return nil, ErrUnsupported }
