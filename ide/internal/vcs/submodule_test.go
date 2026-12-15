package vcs

import (
	"path/filepath"
	"strings"
	"testing"
)

// submoduleConflict is a merge stopped on submodule mod, moved to x on the
// side branch (theirs) and to y on main (ours), with the ids of x and y.
func submoduleConflict(t *testing.T) (work, x, y string) {
	t.Helper()
	sub, _ := repos(t)
	work, _ = repos(t)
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
	return work, git(t, sub, "rev-parse", "x"), git(t, sub, "rev-parse", "y")
}

// staged is the commit the index has for submodule mod.
func stagedModule(t *testing.T, work string) string {
	t.Helper()
	f := strings.Fields(git(t, work, "ls-files", "-s", "--", "mod"))
	if len(f) != 4 || f[0] != gitlink || f[2] != "0" {
		t.Fatalf("mod is not staged as a resolved submodule: %v", f)
	}
	return f[1]
}

// A submodule both sides moved to different commits is listed as a submodule,
// which has no text to merge, and is resolved by taking a side: that side's
// commit is staged, and the submodule's own folder is left as it is.
func TestASubmoduleConflictIsListedAsOne(t *testing.T) {
	t.Parallel()
	work, x, y := submoduleConflict(t)
	list, err := Conflicts(ctx, work)
	if err != nil || len(list.Files) != 1 || !list.Files[0].Submodule || !list.Files[0].Ours || !list.Files[0].Theirs {
		t.Fatalf("%+v %v", list, err)
	}
	head := git(t, filepath.Join(work, "mod"), "rev-parse", "HEAD")
	if err := Resolve(ctx, work, "mod", "theirs"); err != nil {
		t.Fatal(err)
	}
	if got := stagedModule(t, work); got != x {
		t.Fatalf("theirs staged %s, want %s", got, x)
	}
	if git(t, filepath.Join(work, "mod"), "rev-parse", "HEAD") != head {
		t.Fatal("the submodule's folder was checked out")
	}

	work, _, y = submoduleConflict(t)
	if err := Resolve(ctx, work, "mod", "ours"); err != nil {
		t.Fatal(err)
	}
	if got := stagedModule(t, work); got != y {
		t.Fatalf("ours staged %s, want %s", got, y)
	}
}
