package api

import (
	"bytes"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// An error of the system's that reaches the API uncoded is said as what
// happened to which file, and what to do, not as "something went wrong"; the
// log still has the error as it was.
func TestAnErrorOfTheSystemsSaysWhichFileAndWhatToDo(t *testing.T) {
	var logged bytes.Buffer
	c := &Conn{srv: New(Options{Log: log.New(&logged, "", 0)})}
	for _, tc := range []struct {
		err  error
		code proto.Code
		says string
	}{
		{&fs.PathError{Op: "open", Path: "notes.txt", Err: fs.ErrNotExist}, proto.CodeNotFound, "notes.txt is not there: it may have been moved or deleted"},
		{&os.LinkError{Op: "rename", Old: "a.txt", New: "b.txt", Err: fs.ErrPermission}, proto.CodeInvalid, "Flockdeck is not allowed to change or read a.txt. Check its permissions, then try again"},
		{&fs.PathError{Op: "remove", Path: "build.log", Err: ErrInUse}, proto.CodeUnavailable, "another program has build.log open. Close it there, then try again"},
		{&exec.Error{Name: "gopls", Err: exec.ErrNotFound}, proto.CodeUnavailable, "gopls is not installed on the machine, or is not on its PATH. Install it, then try again"},
	} {
		got := c.coded("files.write", tc.err)
		if got.Code != tc.code || got.Message != tc.says {
			t.Errorf("%v became %+v, want %s %q", tc.err, got, tc.code, tc.says)
		}
	}
	if !strings.Contains(logged.String(), "rename a.txt b.txt") {
		t.Errorf("the log lost the error as it was: %q", logged.String())
	}
	// A missing file with no path says nothing the person can look for: it is a fault.
	if got := c.coded("files.write", fs.ErrNotExist); got.Code != proto.CodeInternal {
		t.Errorf("a pathless error became %+v", got)
	}
	if got := c.coded("files.write", io.ErrUnexpectedEOF); got.Code != proto.CodeInternal || got.Message != "something went wrong" {
		t.Errorf("a fault became %+v", got)
	}
}
