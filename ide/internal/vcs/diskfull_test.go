package vcs

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// TestAFullDiskInGitIsSaidPlainly covers a commit or a stage on a full disk:
// git's own words for it, first line and all, were the message.
func TestAFullDiskInGitIsSaidPlainly(t *testing.T) {
	for _, out := range []string{
		"error: unable to write file .git/objects/ab/cdef: No space left on device\nfatal: unable to write new index file",
		"fatal: write error: There is not enough space on the disk.",
	} {
		var pe *proto.Error
		if !errors.As(gitFailed(errors.New(out)), &pe) || pe.Code != proto.CodeUnavailable || pe.Message != api.DiskFullMessage {
			t.Errorf("%q: got %+v, want the disk full message", out, pe)
		}
		if pe != nil && pe.Detail == "" {
			t.Errorf("%q: git's own words are kept as the detail", out)
		}
	}
	var pe *proto.Error
	if errors.As(gitFailed(errors.New("fatal: bad revision 'x'")), &pe); pe.Code != proto.CodeGit {
		t.Errorf("another failure: code %s, want git", pe.Code)
	}
}

// TestAShelfOnAFullDiskIsSaidPlainly covers a write of the host's own, a
// shelf or a stash's record: the system's error went through as git's
// failure, in words ("no space left on device") the check for git's own
// missed.
func TestAShelfOnAFullDiskIsSaidPlainly(t *testing.T) {
	for in, want := range map[error]string{
		&fs.PathError{Op: "write", Path: "shelf.json", Err: api.ErrDiskFull}:           api.DiskFullMessage,
		&fs.PathError{Op: "open", Path: "shelf.json", Err: api.ErrReadOnly}:            api.ReadOnlyMessage,
		errors.New("fatal: unable to create '.git/index.lock': Read-only file system"): api.ReadOnlyMessage,
	} {
		var pe *proto.Error
		if !errors.As(gitFailed(in), &pe) || pe.Code != proto.CodeUnavailable || pe.Message != want {
			t.Errorf("%v: got %+v, want %q", in, pe, want)
		}
	}
}

// TestARefusedFileInGitIsNamedPlainly covers git refused a file by the
// system: its own words were the message, with the path buried in them.
func TestARefusedFileInGitIsNamedPlainly(t *testing.T) {
	for out, want := range map[string]string{
		"error: open(\"src/a.txt\"): Permission denied\nerror: unable to index file 'src/a.txt'": "git was not allowed to use src/a.txt. Check its permissions, then try again.",
		"fatal: Unable to create '/r/.git/index.lock': Permission denied":                        "git was not allowed to use /r/.git/index.lock. Check its permissions, then try again.",
		"fatal: cannot write: Permission denied":                                                 "git was not allowed to use a file of the repository. Check the permissions of its files and .git folder, then try again.",
	} {
		var pe *proto.Error
		if !errors.As(gitFailed(errors.New(out)), &pe) || pe.Message != want || pe.Detail == "" {
			t.Errorf("%q: got %+v, want %q with git's words as the detail", out, pe, want)
		}
	}
}
