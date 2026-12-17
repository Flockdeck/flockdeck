package api

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"

	"github.com/jmwri/flockdeck/ide/proto"
)

// DiskFullMessage is what a write the disk had no room for says, git's too.
// What was being written is still in the window, or still the old file on
// disk.
const DiskFullMessage = "the disk is full; free some space, then try again"

// ReadOnlyMessage is what a write to a disk that takes none says.
const ReadOnlyMessage = "the disk is read-only, so nothing could be saved on it"

// systemError is an error of the system's, or a missing program, as the
// person reads it: what happened, to which file, and what to do. Any other
// error is nil: it is a fault of Flockdeck's, said as one.
//
// A path is said as the system gave it: it is on the machine the person
// owns, and names nothing a log line would not.
func systemError(err error) *proto.Error {
	path := errPath(err)
	var missing *exec.Error
	switch {
	case DiskFull(err):
		return &proto.Error{Code: proto.CodeUnavailable, Message: DiskFullMessage}
	case ReadOnly(err):
		return &proto.Error{Code: proto.CodeUnavailable, Message: ReadOnlyMessage}
	case errors.As(err, &missing) && errors.Is(missing.Err, exec.ErrNotFound):
		return &proto.Error{Code: proto.CodeUnavailable, Message: missing.Name + " is not installed on the machine, or is not on its PATH. Install it, then try again"}
	case path == "":
		// With no path, "not found" or "denied" would not say what to look at.
		return nil
	case InUse(err):
		return &proto.Error{Code: proto.CodeUnavailable, Message: "another program has " + path + " open. Close it there, then try again"}
	case errors.Is(err, fs.ErrPermission):
		return &proto.Error{Code: proto.CodeInvalid, Message: "Flockdeck is not allowed to change or read " + path + ". Check its permissions, then try again"}
	case errors.Is(err, fs.ErrNotExist):
		return &proto.Error{Code: proto.CodeNotFound, Message: path + " is not there: it may have been moved or deleted"}
	}
	return nil
}

// errPath is the file an error of the system's names, or "" for none.
func errPath(err error) string {
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &pe):
		return pe.Path
	case errors.As(err, &le):
		return le.Old
	}
	return ""
}
