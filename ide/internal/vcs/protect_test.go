package vcs

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

func TestStatusAndDiffLeaveOutTheStateDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir() // a repository rooted above it
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	state := filepath.Join(dir, "flockdeck-ide")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{filepath.Join(state, "host.json"), filepath.Join(dir, "ordinary.txt")} {
		if err := os.WriteFile(name, []byte("secret\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files.Protect(state)
	defer files.Protect(filepath.Join(dir, "nothing"))
	ctx := context.Background()
	st, err := Status(ctx, "", dir)
	if err != nil || len(st.Changes) != 1 || st.Changes[0].Path != "ordinary.txt" {
		t.Fatal(st.Changes, err)
	}
	if d, err := Diff(ctx, dir, "flockdeck-ide/host.json", SinceCommit); err != nil || d.Diff != "" {
		t.Error(d.Diff, err)
	}
	if err := Stage(ctx, dir, []string{"flockdeck-ide/host.json"}); err == nil {
		t.Error("staged it")
	}
}

// The conflict list and Resolve left the state directory in, though every other
// method that names paths leaves it out.
func TestConflictsLeaveOutTheStateDirectory(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "state/host.json", "base\n")
	git(t, work, "add", "-A")
	git(t, work, "commit", "-q", "-m", "state")
	git(t, work, "checkout", "-q", "-b", "other")
	write(t, work, "state/host.json", "theirs\n")
	write(t, work, "a.txt", "theirs\n")
	git(t, work, "commit", "-q", "-a", "-m", "theirs")
	git(t, work, "checkout", "-q", "main")
	write(t, work, "state/host.json", "ours\n")
	write(t, work, "a.txt", "ours\n")
	git(t, work, "commit", "-q", "-a", "-m", "ours")
	cmd := exec.Command("git", "merge", "other")
	cmd.Dir = work
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("merged cleanly: %s", out)
	}
	files.Protect(filepath.Join(work, "state"))
	defer files.Protect(filepath.Join(work, "nothing"))
	list, err := Conflicts(ctx, work)
	if err != nil || len(list.Files) != 1 || list.Files[0].Path != "a.txt" {
		t.Fatalf("%+v %v", list, err)
	}
	code(t, Resolve(ctx, work, "state/host.json", "ours"), proto.CodeForbidden)
}
