package history

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// A file changed in a shell before anything kept it gets the committed
// version first, as git's, so the change can be undone.
func TestAFirstChangeKeepsTheCommittedVersionFirst(t *testing.T) {
	f := newFixture(t)
	f.src.Commit(dir, "a.go", []byte("committed"))
	f.src.Put(dir, "a.go", []byte("edited"))
	f.Changed(dir, []string{"a.go"})
	if got := texts(t, f, "a.go"); !slices.Equal(got, []string{"edited", "committed"}) {
		t.Fatalf("versions %q", got)
	}
	if v := f.File(dir, "a.go"); v[1].By.Kind != proto.AuthorGit || v[0].By.Kind != proto.AuthorUnknown {
		t.Errorf("authors %+v", v)
	}
	// Only the first change: a later one keeps just the new content.
	f.now = f.now.Add(time.Minute)
	f.src.Commit(dir, "a.go", []byte("committed again"))
	f.src.Put(dir, "a.go", []byte("edited again"))
	f.Changed(dir, []string{"a.go"})
	if got := texts(t, f, "a.go"); !slices.Equal(got, []string{"edited again", "edited", "committed"}) {
		t.Errorf("versions %q", got)
	}
}

// What history does not keep, it does not keep from the commit either: an
// ignored file, one git has no version of, one that is not text, and any
// change while a git command runs, when the commit may be moving.
func TestTheCommittedVersionFollowsTheSkipRules(t *testing.T) {
	f := newFixture(t)
	for rel, head := range map[string][]byte{"ignored.go": []byte("c"), "binary.dat": {0, 1}, "busy.go": []byte("c")} {
		f.src.Commit(dir, rel, head)
	}
	f.src.Ignore["ignored.go"] = true
	for _, rel := range []string{"ignored.go", "binary.dat", "new.go", "busy.go"} {
		f.src.Put(dir, rel, []byte("now"))
	}
	f.Changed(dir, []string{"ignored.go", "binary.dat", "new.go"})
	done := f.Git(dir, nil)
	f.Changed(dir, []string{"busy.go"})
	done()
	for rel, want := range map[string][]string{"ignored.go": nil, "binary.dat": {"now"}, "new.go": {"now"}, "busy.go": {"now"}} {
		if got := texts(t, f, rel); !slices.Equal(got, want) {
			t.Errorf("%s: versions %q, want %q", rel, got, want)
		}
	}
}

// A sweep keeps a change made anywhere in the checkout once, and a large
// change a part at a time.
func TestASweepKeepsEachChangeOnce(t *testing.T) {
	f := newFixture(t)
	f.src.Commit(dir, "deep/a.go", []byte("committed"))
	f.src.Put(dir, "deep/a.go", []byte("edited"))
	f.Sweep(dir)
	f.Sweep(dir)
	if got := texts(t, f, "deep/a.go"); !slices.Equal(got, []string{"edited", "committed"}) {
		t.Fatalf("versions %q", got)
	}
	for i := range maxSwept + 5 {
		rel := fmt.Sprintf("many/%02d.go", i)
		f.src.Commit(dir, rel, []byte("committed"))
		f.src.Put(dir, rel, []byte("edited"))
	}
	f.Sweep(dir)
	if got := len(f.Folder(dir, "many")); got != maxSwept {
		t.Fatalf("one sweep kept %d files", got)
	}
	f.Sweep(dir)
	if got := len(f.Folder(dir, "many")); got != maxSwept+5 {
		t.Errorf("two sweeps kept %d files", got)
	}
}

// The checkout on disk: Modified lists tracked files changed in the folder
// or the index, relative to a project below the top of the repository, and
// Committed reads HEAD's text up to MaxSize.
func TestCheckoutsListModifiedAndReadCommitted(t *testing.T) {
	repo := t.TempDir()
	project := filepath.Join(repo, "app")
	write := func(rel string, data []byte) {
		t.Helper()
		p := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gittest.Run(t, repo, "init", "-q")
	for _, rel := range []string{"app/edited.go", "app/staged.go", "app/same.go", "app/café.go", "other/edited.go"} {
		write(rel, []byte("committed "+rel))
	}
	write("app/big.txt", bytes.Repeat([]byte("a"), MaxSize+1))
	gittest.Run(t, repo, "add", "-A")
	gittest.Run(t, repo, "commit", "-qm", "init")
	write("app/edited.go", []byte("edited"))
	write("app/staged.go", []byte("staged"))
	gittest.Run(t, repo, "add", "app/staged.go")
	write("app/café.go", []byte("edited"))
	write("other/edited.go", []byte("edited"))
	write("app/untracked.go", []byte("new"))

	got, err := Checkouts{}.Modified(project)
	if err != nil {
		t.Fatal(err)
	}
	keys := slices.Sorted(func(yield func(string) bool) {
		for k := range got {
			if !yield(k) {
				return
			}
		}
	})
	if want := []string{"café.go", "edited.go", "staged.go"}; !slices.Equal(keys, want) {
		t.Fatalf("modified %q, want %q", keys, want)
	}
	before := got["edited.go"]
	time.Sleep(10 * time.Millisecond)
	write("app/edited.go", []byte("edited twice"))
	if again, _ := (Checkouts{}).Modified(project); again["edited.go"] == before {
		t.Error("the stamp did not change with the file")
	}

	base := Checkouts{}.Committed(project, []string{"edited.go", "café.go", "big.txt", "untracked.go"})
	if string(base["edited.go"]) != "committed app/edited.go" || string(base["café.go"]) != "committed app/café.go" || len(base) != 2 {
		t.Errorf("committed %q", base)
	}
	if _, err := (Checkouts{}).Modified(t.TempDir()); err == nil {
		t.Error("a folder that is not a repository listed changes")
	}
}
