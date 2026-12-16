package api

import (
	"io"
	"io/fs"
	"log"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A save, a history write or a state write that the disk has no room for is
// said as such, not as "something went wrong", so that the person frees
// space and tries again with the text still in the editor.
func TestAFullDiskIsSaidAsOne(t *testing.T) {
	c := &Conn{srv: New(Options{Log: log.New(io.Discard, "", 0)})}
	err := c.coded("files.write", &fs.PathError{Op: "write", Path: "a.txt", Err: ErrDiskFull})
	if err.Code != proto.CodeUnavailable || err.Message != DiskFullMessage {
		t.Errorf("got %+v", err)
	}
	if ro := c.coded("files.write", &fs.PathError{Op: "open", Path: "a.txt", Err: ErrReadOnly}); ro.Code != proto.CodeUnavailable || ro.Message != ReadOnlyMessage {
		t.Errorf("a read-only disk became %+v", ro)
	}
	if other := c.coded("files.write", io.ErrUnexpectedEOF); other.Code != proto.CodeInternal {
		t.Errorf("another error became %+v", other)
	}
}
