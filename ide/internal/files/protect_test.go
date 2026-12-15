package files

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// linkDir makes link lead to target: a junction on Windows, which needs no
// privilege, and a symlink elsewhere.
func linkDir(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Skipf("mklink: %v %s", err, out)
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func TestTheStateDirectoryIsRefused(t *testing.T) {
	root := t.TempDir() // a project rooted above it
	state := filepath.Join(root, "config", "flockdeck-ide")
	if err := os.MkdirAll(filepath.Join(state, "identity"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		filepath.Join(state, "host.json"):             "needle token",
		filepath.Join(state, "identity", "seed"):      "needle key",
		filepath.Join(root, "config", "ordinary.txt"): "needle fine",
	} {
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	linkDir(t, state, filepath.Join(root, "link"))
	Protect(state)
	defer Protect(filepath.Join(root, "nothing"))

	paths := []string{"config/flockdeck-ide/host.json", "config/flockdeck-ide/identity/seed", "link/host.json"}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		paths = append(paths, "CONFIG/Flockdeck-IDE/host.json")
	}
	for _, p := range paths {
		if data, _, err := Read(root, p); err == nil {
			t.Errorf("read %s: %s", p, data)
		}
		if err := Write(root, p+".new", "", []byte("x")); err == nil {
			t.Error("wrote beside", p)
		}
		if err := Delete(root, p); err == nil {
			t.Error("deleted", p)
		}
		if err := Rename(root, p, "taken"); err == nil {
			t.Error("moved", p)
		}
		if err := Copy(root, p, "copied"); err == nil {
			t.Error("copied", p)
		}
	}
	if _, err := Tree(root, "config/flockdeck-ide"); err == nil {
		t.Error("listed it")
	}
	tree, err := Tree(root, "config")
	if err != nil || len(tree.Entries) != 1 || tree.Entries[0].Name != "ordinary.txt" {
		t.Error(tree.Entries, err)
	}
	// Nor can a folder that holds it be taken away.
	if err := Delete(root, "config"); err == nil {
		t.Error("deleted the folder above")
	}
	if err := Rename(root, "config", "elsewhere"); err == nil {
		t.Error("moved the folder above")
	}
	if err := Copy(root, "config", "elsewhere"); err == nil {
		t.Error("copied the folder above")
	}
	if err := Create(root, "config/flockdeck-ide/new", proto.KindFile, nil); err == nil {
		t.Error("created a file in it")
	}
	names, err := Names(context.Background(), root)
	if err != nil || strings.Contains(strings.Join(names.Paths, " "), "host.json") || strings.Contains(strings.Join(names.Paths, " "), "seed") {
		t.Error(names.Paths, err)
	}
	var hits bytes.Buffer
	if err := Search(context.Background(), root, Query{Text: "needle"}, &hits); err != nil {
		t.Fatal(err)
	}
	if s := hits.String(); !strings.Contains(s, "ordinary.txt") || strings.Contains(s, "token") || strings.Contains(s, "key") {
		t.Error(s)
	}
	if got, ok := snapshot(root, "config", nil); !ok || len(got) != 1 {
		t.Error("the watcher sees", got)
	}
	if _, ok := snapshot(root, "config/flockdeck-ide", nil); ok {
		t.Error("the watcher looks inside")
	}
	if _, err := (&Projects{}).Open(filepath.Join(state, "identity")); err == nil {
		t.Error("opened as a project")
	}
	if data, _, err := Read(root, "config/ordinary.txt"); err != nil || string(data) != "needle fine" {
		t.Error(err)
	}
}

// files.read asks for a file's size before it reads it. That answer must not
// tell a watching device which names exist in the state directory.
func TestSizeRefusesTheStateDirectory(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, "state")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "host.json"), []byte("token"), 0o600); err != nil {
		t.Fatal(err)
	}
	Protect(state)
	defer Protect(filepath.Join(root, "nothing"))
	for _, p := range []string{"state/host.json", "state/missing.json"} {
		_, err := Size(root, p)
		wantCode(t, err, proto.CodeForbidden)
	}
}

// Links are resolved before os.Root is given a path, so what a junction leads
// to has to be checked as well as its name: one into the state directory and
// one into .git, for reading, listing, saving and deleting.
func TestAJunctionDoesNotReachTheStateDirectoryOrChangeGit(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, "state")
	put(t, root, "state/host.json", "token")
	put(t, root, ".git/config", "[core]")
	put(t, root, ".git/hooks/keep", "k")
	linkDir(t, state, filepath.Join(root, "s"))
	linkDir(t, filepath.Join(root, ".git"), filepath.Join(root, "g"))
	Protect(state)
	defer Protect(filepath.Join(root, "nothing"))

	// The state directory is refused through a link for everything.
	if data, _, err := Read(root, "s/host.json"); err == nil {
		t.Errorf("read s/host.json: %s", data)
	}
	if _, err := Size(root, "s/host.json"); err == nil {
		t.Error("sized s/host.json")
	}
	if res, err := Tree(root, "s"); err == nil {
		t.Errorf("listed s: %+v", res.Entries)
	}
	// Git's own files may be read through a link, as by name, but not changed.
	if data, _, err := Read(root, "g/config"); err != nil || string(data) != "[core]" {
		t.Errorf("read g/config: %q, %v", data, err)
	}
	if _, err := Size(root, "g/config"); err != nil {
		t.Errorf("size g/config: %v", err)
	}
	for _, p := range []string{"g", "g/hooks"} {
		if _, err := Tree(root, p); err != nil {
			t.Errorf("list %s: %v", p, err)
		}
	}
	for _, p := range []string{"s/host.json", "g/config"} {
		if err := Write(root, p, "", []byte("x")); err == nil {
			t.Errorf("wrote %s", p)
		}
		if err := Delete(root, p); err == nil {
			t.Errorf("deleted %s", p)
		}
	}
	if get(t, root, "state/host.json") != "token" || get(t, root, ".git/config") != "[core]" {
		t.Error("a file behind a junction changed")
	}
	// The links themselves may still be removed.
	if err := Delete(root, "g"); err != nil {
		t.Errorf("removing the link: %v", err)
	}
	if get(t, root, ".git/hooks/keep") != "k" {
		t.Error("removing the link removed what it led to")
	}
}

// A watched folder that is a link, pointed at the state directory between two
// full looks, reports nothing of what is in it.
func TestAWatchedLinkPointedAtTheStateDirectoryReportsNothing(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	safe := filepath.Join(dir, "safe")
	for _, d := range []string{state, safe} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	Protect(state)
	defer Protect(filepath.Join(dir, "nothing"))
	link := filepath.Join(dir, "l")
	linkDir(t, safe, link)
	var got []string
	w := NewWatcher(func(e proto.FilesChanged) { got = append(got, e.Paths...) })
	w.recheck = time.Hour
	c := proto.CheckoutParams{ProjectID: "p"}
	w.Watch(c, dir, context.Background())
	w.Seen(c, "l")
	w.Poll()
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	linkDir(t, state, link)
	if err := os.WriteFile(filepath.Join(state, "host.json"), []byte("token"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.Poll()
	for _, p := range got {
		if strings.HasPrefix(p, "l/") {
			t.Fatalf("reported %q from the state directory", p)
		}
	}
}

// A link to the state directory is left out of a listing, whether it is the
// first entry of its folder asked about, or one of many after the folder has
// been read whole.
func TestAListingLeavesOutLinksToTheStateDirectory(t *testing.T) {
	root, state := t.TempDir(), t.TempDir()
	Protect(state)
	defer Protect(filepath.Join(root, "nothing"))
	if err := os.Mkdir(filepath.Join(root, "many"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"b.txt", "many/a.txt", "many/b.txt", "many/c.txt"} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	linkDir(t, state, filepath.Join(root, "alink"))
	linkDir(t, state, filepath.Join(root, "many", "zlink"))
	names, err := Names(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(names.Paths, " "); got != "b.txt many/a.txt many/b.txt many/c.txt" {
		t.Errorf("listed %q", got)
	}
}

// A listing resolves the whole path of the checkout once, and of no plain
// folder in it: for 20,000 files in 400 folders that took most of a second.
func TestAListingResolvesOnlyTheCheckout(t *testing.T) {
	root := t.TempDir()
	for d := range 20 {
		dir := filepath.Join(root, "pkg"+strconv.Itoa(d), "inner")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for f := range 5 {
			if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(f)+".go"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	Protect(t.TempDir())
	defer Protect(filepath.Join(root, "nothing"))
	calls := 0
	isProtected = func(path string) bool { calls++; return Protected(path) }
	defer func() { isProtected = Protected }()
	names, err := Names(context.Background(), root)
	if err != nil || len(names.Paths) != 100 {
		t.Fatalf("%d %v", len(names.Paths), err)
	}
	// One for the checkout in refuse, one for its top folder in the shield.
	if calls > 2 {
		t.Errorf("resolved %d whole paths", calls)
	}
}

// A folder's listing resolves the whole path of no plain folder in it: for
// the 1,000 folders at the top of a large repository that took 4.7 s. The
// state directory is still left out when it is one of them.
func TestAFolderListingResolvesNoPlainFolder(t *testing.T) {
	root := t.TempDir()
	for d := range 20 {
		if err := os.MkdirAll(filepath.Join(root, "pkg"+strconv.Itoa(d)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	state := filepath.Join(root, "pkg7")
	Protect(state)
	defer Protect(filepath.Join(root, "nothing"))
	var resolved []string
	isProtected = func(path string) bool { resolved = append(resolved, path); return Protected(path) }
	defer func() { isProtected = Protected }()
	tree, err := Tree(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Entries) != 19 || slices.ContainsFunc(tree.Entries, func(e proto.Entry) bool { return e.Name == "pkg7" }) {
		t.Errorf("listed %d entries, the state directory among them: %v", len(tree.Entries), tree.Entries)
	}
	if slices.ContainsFunc(resolved, func(p string) bool { return p != root }) {
		t.Errorf("resolved the whole paths of %q, want only the folder listed", resolved)
	}
}

// A hard link in a checkout to a file of the state directory is a plain file
// there, under a name no path check refuses; what it holds is still refused.
func TestAHardLinkToAStateFileIsNotRead(t *testing.T) {
	state := t.TempDir()
	if err := os.MkdirAll(filepath.Join(state, "identity"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"keys.json": "needle keys", "identity/seed": "needle seed"} {
		if err := os.WriteFile(filepath.Join(state, filepath.FromSlash(name)), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	for _, l := range [][2]string{{"keys.json", "k.txt"}, {"identity/seed", "s.txt"}} {
		if err := os.Link(filepath.Join(state, filepath.FromSlash(l[0])), filepath.Join(dir, l[1])); err != nil {
			t.Skip(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "plain.txt"), []byte("needle plain"), 0o600); err != nil {
		t.Fatal(err)
	}
	Protect(state)
	defer Protect(filepath.Join(dir, "nothing"))

	for _, p := range []string{"k.txt", "s.txt"} {
		if data, _, err := Read(dir, p); err == nil {
			t.Errorf("read %s: %s", p, data)
		}
		if err := Copy(dir, p, p+".copy"); err == nil {
			t.Errorf("copied %s", p)
		}
		if !LinksToState(filepath.Join(dir, p)) {
			t.Errorf("%s is not seen as a state file", p)
		}
	}
	if data, _, err := Read(dir, "plain.txt"); err != nil || string(data) != "needle plain" {
		t.Errorf("plain file: %q %v", data, err)
	}
	if LinksToState(filepath.Join(dir, "plain.txt")) {
		t.Error("a plain file is seen as a state file")
	}
	var out bytes.Buffer
	if err := Search(context.Background(), dir, Query{Text: "needle"}, &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); strings.Contains(got, "keys") || strings.Contains(got, "seed") || !strings.Contains(got, "plain") {
		t.Errorf("search found %s", got)
	}
}
