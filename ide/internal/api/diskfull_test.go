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
	err := c.coded("files.write", &fs.PathError{Op: "write", Path: "a.txt", Err: errDiskFull})
	if err.Code != proto.CodeUnavailable || err.Message != diskFullMessage {
		t.Errorf("got %+v", err)
	}
	if other := c.coded("files.write", io.ErrUnexpectedEOF); other.Code != proto.CodeInternal {
		t.Errorf("another error became %+v", other)
	}
}
