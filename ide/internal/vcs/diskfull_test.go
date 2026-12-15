package vcs

import (
	"errors"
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
