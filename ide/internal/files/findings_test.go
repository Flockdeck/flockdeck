package files

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestChangesCannotReachGitThroughAFolderLink(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, ".git/hooks/keep", "k")
	put(t, dir, "plain.txt", "p")
	if err := os.Symlink(".git", filepath.Join(dir, "g")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if err := os.Symlink("g", filepath.Join(dir, "gg")); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{"g", "gg"} {
		hook := link + "/hooks/pre-commit"
		wantCode(t, Write(dir, hook, "", []byte("x")), proto.CodeInvalid)
		wantCode(t, Create(dir, hook, proto.KindFile), proto.CodeInvalid)
		wantCode(t, Create(dir, link+"/d", proto.KindDir), proto.CodeInvalid)
		wantCode(t, Rename(dir, "plain.txt", hook), proto.CodeInvalid)
		wantCode(t, Rename(dir, link+"/hooks/keep", "taken"), proto.CodeInvalid)
		wantCode(t, Delete(dir, link+"/hooks/keep"), proto.CodeInvalid)
	}
	// The link itself is the user's own, and is removed without being followed.
	if err := Delete(dir, "gg"); err != nil {
		t.Fatal(err)
	}
	if get(t, dir, ".git/hooks/keep") != "k" {
		t.Error("git's file changed")
	}
}

func TestChangesCannotReachGitThroughAJunction(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("junctions are Windows")
	}
	dir := t.TempDir()
	put(t, dir, ".git/hooks/keep", "k")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(dir, "j"), filepath.Join(dir, ".git")).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if err := Write(dir, "j/hooks/pre-commit", "", []byte("x")); err == nil {
		t.Error("wrote through the junction")
	}
	if err := Delete(dir, "j/hooks/keep"); err == nil {
		t.Error("deleted through the junction")
	}
	if get(t, dir, ".git/hooks/keep") != "k" {
		t.Error("git's file changed")
	}
}

func TestReopeningAProjectKeepsItsID(t *testing.T) {
	state, root := t.TempDir(), t.TempDir()
	p, err := OpenProjects(state)
	if err != nil {
		t.Fatal(err)
	}
	first, err := p.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Rename(first.ID, "mine"); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(first.ID); err != nil {
		t.Fatal(err)
	}
	if p, err = OpenProjects(state); err != nil {
		t.Fatal(err)
	}
	again, err := p.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != first.ID || again.Name != "mine" || len(p.List()) != 1 {
		t.Errorf("reopened as %+v, was %s", again, first.ID)
	}
}

// A junction was listed as an empty file, so clicking it failed with "that is
// not a file". It is a link to a folder, as a symlink is.
func TestAJunctionIsListedAsALink(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("junctions are Windows")
	}
	dir := t.TempDir()
	put(t, dir, "real/f.txt", "f")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(dir, "j"), filepath.Join(dir, "real")).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	res, err := Tree(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range res.Entries {
		if e.Name == "j" && e.Kind != proto.KindSymlink {
			t.Errorf("the junction is listed as %s", e.Kind)
		}
	}
}

// Moving a folder into itself gave the system's "The parameter is incorrect".
func TestAFolderCannotBeMovedIntoItself(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "d/f.txt", "f")
	for _, to := range []string{"d/sub", "d/a/b"} {
		err := Rename(dir, "d", to)
		wantCode(t, err, proto.CodeInvalid)
		if err != nil && !strings.Contains(err.Error(), "into itself") {
			t.Errorf("%s: %v", to, err)
		}
	}
	if get(t, dir, "d/f.txt") != "f" {
		t.Error("the folder changed")
	}
	if err := Rename(dir, "d", "dd"); err != nil {
		t.Errorf("a sibling whose name starts the same: %v", err)
	}
}
