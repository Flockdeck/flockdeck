package files

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestChangesCannotReachGitThroughAFolderLink(t *testing.T) {
	t.Parallel()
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
		wantCode(t, Create(dir, hook, proto.KindFile, nil), proto.CodeInvalid)
		wantCode(t, Create(dir, link+"/d", proto.KindDir, nil), proto.CodeInvalid)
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

func TestReopeningAProjectKeepsItsID(t *testing.T) {
	t.Parallel()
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

// blockConfig puts a folder where config.json is saved, which a file cannot
// replace, so every save fails until the returned func takes it away.
func blockConfig(t *testing.T, state string) (unblock func()) {
	t.Helper()
	path := filepath.Join(state, "config.json")
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, saved, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// Opening or closing a project that cannot be saved changes nothing, so the
// next save, of anything, neither loses a closed project nor lists one twice.
func TestAProjectChangeThatCannotBeSavedIsNotWrittenLater(t *testing.T) {
	t.Parallel()
	state, closedRoot, openRoot := t.TempDir(), t.TempDir(), t.TempDir()
	p, err := OpenProjects(state)
	if err != nil {
		t.Fatal(err)
	}
	closed, err := p.Open(closedRoot)
	if err != nil {
		t.Fatal(err)
	}
	open, err := p.Open(openRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Close(closed.ID); err != nil {
		t.Fatal(err)
	}

	unblock := blockConfig(t, state)
	if _, err := p.Open(closedRoot); err == nil {
		t.Fatal("a reopen that was not saved succeeded")
	}
	if err := p.Close(open.ID); err == nil {
		t.Fatal("a close that was not saved succeeded")
	}
	unblock()
	if err := p.SetValue("theme", "dark"); err != nil {
		t.Fatal(err)
	}

	for _, q := range []*Projects{p, mustOpenProjects(t, state)} {
		ids := func(list []proto.Project) []string {
			var out []string
			for _, x := range list {
				out = append(out, x.ID)
			}
			return out
		}
		if got := ids(q.List()); !slices.Equal(got, []string{open.ID}) {
			t.Errorf("open projects %v, want %s", got, open.ID)
		}
		if got := ids(q.Closed()); !slices.Equal(got, []string{closed.ID}) {
			t.Errorf("closed projects %v, want %s", got, closed.ID)
		}
	}
}

func mustOpenProjects(t *testing.T, state string) *Projects {
	t.Helper()
	p, err := OpenProjects(state)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// A closed project's sessions can keep running. The client lists them under
// the project's name and offers to open its folder, which it reads here.
func TestClosedProjectsAreListedUntilReopened(t *testing.T) {
	t.Parallel()
	state, root := t.TempDir(), t.TempDir()
	p, err := OpenProjects(state)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Closed(); len(got) != 0 {
		t.Fatalf("closed before any close: %+v", got)
	}
	first, err := p.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Close(first.ID); err != nil {
		t.Fatal(err)
	}
	// Kept across a restart of the host.
	if p, err = OpenProjects(state); err != nil {
		t.Fatal(err)
	}
	if got := p.Closed(); len(got) != 1 || got[0].ID != first.ID || got[0].Root != first.Root {
		t.Fatalf("closed = %+v, want %+v", got, first)
	}
	if _, err := p.Open(root); err != nil {
		t.Fatal(err)
	}
	if got := p.Closed(); len(got) != 0 {
		t.Errorf("still closed after reopening: %+v", got)
	}
}

// A junction was listed as an empty file, so clicking it failed with "that is
// not a file". It is a link to a folder, as a symlink is.
func TestAJunctionIsListedAsALink(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		// The same folder in other letters.
		wantCode(t, Rename(dir, "d", "D/sub"), proto.CodeInvalid)
	}
	if err := Rename(dir, "d", "dd"); err != nil {
		t.Errorf("a sibling whose name starts the same: %v", err)
	}
}

// A link to a folder inside the checkout says so, and lists through the link.
// One leading outside, or into git's own folder, does not.
func TestALinkToAFolderCanBeListed(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dir := filepath.Join(base, "project")
	put(t, dir, "real/f.txt", "f")
	put(t, dir, ".git/HEAD", "ref")
	put(t, base, "outside/s.txt", "s")
	linkDir(t, filepath.Join(dir, "real"), filepath.Join(dir, "in"))
	linkDir(t, filepath.Join(base, "outside"), filepath.Join(dir, "out"))
	linkDir(t, filepath.Join(dir, ".git"), filepath.Join(dir, "g"))
	res, err := Tree(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	target := map[string]proto.EntryKind{}
	for _, e := range res.Entries {
		if e.Kind != proto.KindSymlink {
			continue
		}
		target[e.Name] = e.Target
	}
	if target["in"] != proto.KindDir || target["out"] != "" || target["g"] != "" {
		t.Errorf("targets %v", target)
	}
	in, err := Tree(dir, "in")
	if err != nil || len(in.Entries) != 1 || in.Entries[0].Name != "f.txt" {
		t.Errorf("listing through the link: %+v %v", in, err)
	}
	// What is listed can be opened and saved.
	b, version, err := Read(dir, "in/f.txt")
	if err != nil || string(b) != "f" {
		t.Fatalf("read through the link: %q %v", b, err)
	}
	if err := Write(dir, "in/f.txt", version, []byte("g")); err != nil {
		t.Fatalf("save through the link: %v", err)
	}
	if get(t, dir, "real/f.txt") != "g" {
		t.Error("the save did not reach the file")
	}
	if _, err := Tree(dir, "out"); err == nil {
		t.Error("listed a folder outside through a link")
	}
	if err := Write(dir, "g/hooks/x", "", []byte("x")); err == nil {
		t.Error("wrote into git's folder through a link")
	}
}

// A project opened through a junction or link to its real folder: a junction
// inside it names its target by the real path, which was read as outside the
// project, so the folder it leads to could not be opened.
func TestAnInnerJunctionWorksInAProjectOpenedThroughOne(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("junctions are Windows")
	}
	base := t.TempDir()
	real := filepath.Join(base, "real")
	put(t, real, "sub/f.txt", "f")
	opened := filepath.Join(base, "opened")
	for _, j := range [][2]string{{opened, real}, {filepath.Join(real, "j"), filepath.Join(real, "sub")}} {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", j[0], j[1]).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	if data, _, err := Read(opened, "j/f.txt"); err != nil || string(data) != "f" {
		t.Fatalf("read %q, %v", data, err)
	}
	if _, err := Tree(opened, "j"); err != nil {
		t.Fatal(err)
	}
}

// A Watch device's file list and search asked InGit of every file, which
// resolves each folder of the path from the drive's root: about a minute for
// the 50,000 names of a large project. The filter resolves each folder once,
// and says the same of every path.
func TestTheGitFilterAgreesWithInGitAndResolvesEachFolderOnce(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, ".git/config", "c")
	put(t, dir, ".git/hooks/pre-commit", "h")
	for i := range 20 {
		for j := range 10 {
			put(t, dir, fmt.Sprintf("d%d/f%d.txt", i, j), "f")
		}
	}
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(dir, "d0", "j"), filepath.Join(dir, ".git")).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	} else if err := os.Symlink("../.git", filepath.Join(dir, "d0", "j")); err != nil {
		t.Fatal(err)
	}
	all := []string{".git/config", ".git/hooks/pre-commit", "d0/j", "d0/j/config", "d0/j/hooks/pre-commit", "missing/x"}
	for i := range 20 {
		for j := range 10 {
			all = append(all, fmt.Sprintf("d%d/f%d.txt", i, j))
		}
	}
	calls := 0
	inGit = func(dir, rel string) bool { calls++; return InGit(dir, rel) }
	defer func() { inGit = InGit }()
	filter := gitFilter(dir)
	for _, p := range all {
		if got, want := filter(p), InGit(dir, p); got != want {
			t.Errorf("%s: the filter says %v, InGit %v", p, got, want)
		}
	}
	if calls > 40 {
		t.Errorf("InGit was asked %d times for %d paths in 24 folders", calls, len(all))
	}
}

// Moving a folder into itself through a link to it gave the system's "The
// parameter is incorrect", as the plain case did before it was checked.
func TestAFolderCannotBeMovedIntoItselfThroughALink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "d/f.txt", "f")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(dir, "j"), filepath.Join(dir, "d")).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	} else if err := os.Symlink("d", filepath.Join(dir, "j")); err != nil {
		t.Fatal(err)
	}
	err := Rename(dir, "d", "j/sub")
	if err == nil || !strings.Contains(err.Error(), "into itself") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "d", "f.txt")); err != nil {
		t.Fatal(err)
	}
}
