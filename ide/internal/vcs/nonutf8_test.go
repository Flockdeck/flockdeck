package vcs

import (
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A name that is not UTF-8 reaches the window with U+FFFD in place of its
// bad bytes, and comes back as a different name. When a file with that other
// name exists, an action on the first would land on it, so a path with
// U+FFFD is refused. The Latin-1 name is made in the index only, which any
// system allows.
func TestAPathWithTheReplacementCharacterIsRefused(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	blob := git(t, work, "hash-object", "-w", "a.txt")
	git(t, work, "update-index", "--add", "--cacheinfo", "100644,"+blob+",caf\xe9.txt")
	write(t, work, "caf�.txt", "keep me\n")
	git(t, work, "add", "caf�.txt")
	git(t, work, "commit", "-qm", "both names")
	write(t, work, "caf�.txt", "my unsaved work\n")

	code(t, Revert(ctx, work, []string{"caf�.txt"}), proto.CodeInvalid)
	if read(t, work, "caf�.txt") != "my unsaved work\n" {
		t.Fatal("a revert meant for another name reached this file")
	}
	_, err := Diff(ctx, work, "caf�.txt", SinceCommit)
	code(t, err, proto.CodeInvalid)
}
