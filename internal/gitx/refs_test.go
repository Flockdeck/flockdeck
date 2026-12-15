package gitx

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHasRefReadsLooseAndPackedRefsWithoutGit(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	gitRun(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitRun(t, repo, "update-ref", "refs/remotes/origin/feature/x", "HEAD")
	tree := filepath.Join(t.TempDir(), "tree")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "side", tree)

	check := func(when string) {
		t.Helper()
		for _, c := range []struct {
			dir, ref   string
			has, known bool
		}{
			{repo, "refs/remotes/origin/main", true, true},
			{repo, "refs/remotes/origin/feature/x", true, true},
			{repo, "refs/remotes/origin/feature", false, true}, // a folder of refs
			{repo, "refs/remotes/origin/gone", false, true},
			{tree, "refs/remotes/origin/main", true, true}, // a linked worktree's repository
			{filepath.Join(repo, "sub"), "refs/remotes/origin/main", false, false},
			{repo, "refs/remotes/../../config", false, false},
			{repo, "origin/main", false, false},
		} {
			if has, known := HasRef(c.dir, c.ref); has != c.has || known != c.known {
				t.Errorf("%s: HasRef(%s, %s) = %v, %v; want %v, %v", when, c.dir, c.ref, has, known, c.has, c.known)
			}
		}
	}
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	check("loose")
	gitRun(t, repo, "pack-refs", "--all")
	check("packed")
}

// A status of the worktree list ran with the index lock git may take to
// write back what it refreshed, and so could collide with an agent's commit.
func TestStatusOfLeavesTheIndexAlone(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	readme := filepath.Join(repo, "README.md")
	// Same content, new time: a status that may write refreshes the index.
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(readme, later, later); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(repo, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if st := StatusOf(repo); st.Unreadable || st.Dirty != 0 {
		t.Fatalf("status %+v", st)
	}
	after, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("a status wrote the index")
	}
}
