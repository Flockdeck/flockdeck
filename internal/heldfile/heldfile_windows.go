//go:build windows

package heldfile

import (
	"errors"
	"syscall"
)

// sharingViolation is what Windows gives for a file refused because another
// program has it open. Go's syscall package does not name it.
const sharingViolation = syscall.Errno(32)

// Is reports whether err may be Windows refusing a change to a file because
// another program has it open. Replacing or deleting a file that is open
// without leave to delete it is refused with a sharing violation or with
// access denied, whichever the call; a read-only file, or a folder in the
// way of a rename, gets access denied too, and is waited out with it,
// briefly and for nothing.
func Is(err error) bool {
	return errors.Is(err, sharingViolation) || errors.Is(err, syscall.ERROR_ACCESS_DENIED)
}

// SharingViolation reports whether a failed open means, for certain, that
// another program has the file open now.
func SharingViolation(err error) bool { return errors.Is(err, sharingViolation) }

// Hold opens the file at path as a virus scanner or another editor may: for
// reading, letting others read and write it but not delete, rename or
// replace it, until release. It is for tests, to hold a file in the way of a
// change.
func Hold(path string) (release func(), err error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil,
		syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return nil, err
	}
	return func() { _ = syscall.CloseHandle(h) }, nil
}
