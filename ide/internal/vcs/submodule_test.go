package vcs

import (
	"path/filepath"
	"testing"
)

// A submodule both sides moved to different commits is listed as a submodule,
// which has no text to merge, and is resolved by taking a side.
func TestASubmoduleConflictIsListedAsOne(t *testing.T) {
	sub, _ := repos(t)
	work, _ := repos(t)
	git(t, work, "-c", "protocol.file.allow=always", "submodule", "add", "file://"+filepath.ToSlash(sub), "mod")
	commitAll(t, work, "add submodule")
	for _, side := range []string{"x", "y"} {
		git(t, sub, "checkout", "-q", "-b", side, "main")
		write(t, sub, "a.txt", side+"\n")
		commitAll(t, sub, side)
	}
	m := filepath.Join(work, "mod")
	git(t, m, "-c", "protocol.file.allow=always", "fetch", "-q", "origin")
	git(t, work, "checkout", "-q", "-b", "side")
	git(t, m, "checkout", "-q", "origin/x")
	commitAll(t, work, "side moves mod")
	git(t, work, "checkout", "-q", "main")
	git(t, work, "submodule", "update", "-q")
	git(t, m, "checkout", "-q", "origin/y")
	commitAll(t, work, "main moves mod")
	if _, err := mayConflict(ctx, work, "merge", "side"); err != nil {
		t.Fatal(err)
	}
	list, err := Conflicts(ctx, work)
	if err != nil || len(list.Files) != 1 || !list.Files[0].Submodule || !list.Files[0].Ours || !list.Files[0].Theirs {
		t.Fatalf("%+v %v", list, err)
	}
	if err := Resolve(ctx, work, "mod", "theirs"); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "ls-files", "-s", "mod"); got[:7] != "160000 " {
		t.Fatalf("the submodule was not staged as one: %q", got)
	}
}
