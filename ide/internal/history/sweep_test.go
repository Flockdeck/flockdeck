package history

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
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

	got, err := Checkouts{}.Modified(project, "")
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
	if again, _ := (Checkouts{}).Modified(project, ""); again["edited.go"] == before {
		t.Error("the stamp did not change with the file")
	}

	base, _ := Checkouts{}.Committed(project, []string{"edited.go", "café.go", "big.txt", "untracked.go"})
	if string(base["edited.go"]) != "committed app/edited.go" || string(base["café.go"]) != "committed app/café.go" || len(base) != 2 {
		t.Errorf("committed %q", base)
	}
	if _, err := (Checkouts{}).Modified(t.TempDir(), ""); err == nil {
		t.Error("a folder that is not a repository listed changes")
	}
}

// A checkout where nothing changes is swept half as often each time, down to
// sweepQuiet. A change the watcher reports has it swept at the next round,
// and a change found or a session's shell command at every round.
func TestAQuietCheckoutIsSweptLessOften(t *testing.T) {
	f := newFixture(t)
	f.src.Commit(dir, "a.go", []byte("committed"))
	f.src.Put(dir, "a.go", []byte("committed"))
	asked := func() int {
		f.src.mu.Lock()
		defer f.src.mu.Unlock()
		return f.src.Asked[dir]
	}
	// One round every sweepEvery for this long: which rounds sweep.
	rounds := func(n int) []int {
		var swept []int
		for i := range n {
			before := asked()
			f.sweepDue(context.Background(), []string{dir})
			if asked() > before {
				swept = append(swept, i)
			}
			f.now = f.now.Add(sweepEvery)
		}
		return swept
	}
	// Waits of 30 s, 60 s, then 2 minutes at most.
	if got := rounds(32); !slices.Equal(got, []int{0, 2, 6, 14, 22, 30}) {
		t.Fatalf("quiet rounds swept %v", got)
	}
	f.Changed(dir, []string{"b.go"})
	if got := rounds(3); !slices.Equal(got, []int{0, 2}) {
		t.Errorf("after the watcher saw a change, rounds swept %v", got)
	}
	f.src.Put(dir, "a.go", []byte("edited"))
	rounds(8)
	f.ShellStarted(dir, "s1", "call-1", proto.HistoryAuthor{Kind: proto.AuthorSession, Name: "Figs"})
	if got := rounds(4); !slices.Equal(got, []int{0, 1, 2, 3}) {
		t.Errorf("while a shell command ran, rounds swept %v", got)
	}
	f.Git(dir, nil)()
	f.now = f.now.Add(gitFor)
	f.sweepDue(context.Background(), nil)
	if len(f.plans) != 0 || len(f.swept) != 0 {
		t.Error("a checkout no longer open keeps its plan")
	}
	// Each checkout git ran in once is not kept for the life of the host.
	if len(f.gitTill) != 0 {
		t.Errorf("a git run that ended long ago is still kept: %v", f.gitTill)
	}
}

// The sweep compares the folder with the index in every open checkout with no
// click, so while the repository's own configuration names a clean filter it
// reads nothing and runs nothing.
func TestTheSweepRunsNoFilterTheRepositoryNames(t *testing.T) {
	repo := t.TempDir()
	marker := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	gittest.Run(t, repo, "init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, repo, "add", "-A")
	gittest.Run(t, repo, "commit", "-qm", "init")
	if err := os.WriteFile(filepath.Join(repo, ".gitattributes"), []byte("*.txt filter=x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, repo, "config", "filter.x.clean", "echo ran >> '"+marker+"'; cat")
	// The same size, so git reads the file to tell.
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Checkouts{}.Modified(repo, "")
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("the sweep ran the repository's clean filter")
	}
	var unsafe *gitx.UnsafeConfigError
	if !errors.As(err, &unsafe) {
		t.Errorf("err %v, want the setting named", err)
	}
}

// In a project folder that holds repositories rather than being one, the
// sweep, the committed versions and the reflog are read from each repository,
// and named by their paths in the folder. Reading the folder itself failed,
// so a change made in a shell was never kept and a first change could not be
// undone.
func TestAFolderOfRepositoriesIsReadRepositoryByRepository(t *testing.T) {
	root := gittest.MultiRepo(t)
	for _, rel := range []string{"api/README.md", "libs/shared/README.md", "notes.md"} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), []byte("edited\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Checkouts{}.Modified(root, "")
	if err != nil {
		t.Fatal(err)
	}
	keys := slices.Sorted(maps.Keys(got))
	if want := []string{"api/README.md", "libs/shared/README.md"}; !slices.Equal(keys, want) {
		t.Errorf("modified %q, want %q", keys, want)
	}

	base, _ := Checkouts{}.Committed(root, []string{"api/README.md", "libs/shared/README.md", "notes.md", "web/missing.md"})
	if string(base["api/README.md"]) != "# api\n" || string(base["libs/shared/README.md"]) != "# libs/shared\n" || len(base) != 2 {
		t.Errorf("committed %q", base)
	}

	moves, err := Checkouts{}.Moves(root, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	heads := map[string]bool{}
	for _, rel := range []string{"api", "libs/shared", "web"} {
		heads[gittest.Run(t, filepath.Join(root, filepath.FromSlash(rel)), "rev-parse", "HEAD")] = true
	}
	if len(moves) != 3 {
		t.Fatalf("moves %+v, want the first commit of each repository", moves)
	}
	for i, m := range moves {
		if !heads[m.Commit] {
			t.Errorf("move %s is of no repository", m.Commit)
		}
		if i > 0 && m.Moved.After(moves[i-1].Moved) {
			t.Errorf("moves are not newest first: %+v", moves)
		}
	}
}

// A worktree set, whose checkouts are linked worktrees rather than
// repositories, is read worktree by worktree like a folder of repositories.
func TestAWorktreeSetIsReadWorktreeByWorktree(t *testing.T) {
	root := gittest.MultiRepo(t)
	set := root + "-login"
	for _, rel := range []string{"api", "libs/shared"} {
		gittest.Run(t, filepath.Join(root, filepath.FromSlash(rel)), "worktree", "add", "-q", "-b", "login", filepath.Join(set, filepath.FromSlash(rel)))
		if err := os.WriteFile(filepath.Join(set, filepath.FromSlash(rel), "README.md"), []byte("edited\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Checkouts{}.Modified(set, "")
	if err != nil {
		t.Fatal(err)
	}
	if keys, want := slices.Sorted(maps.Keys(got)), []string{"api/README.md", "libs/shared/README.md"}; !slices.Equal(keys, want) {
		t.Errorf("modified %q, want %q", keys, want)
	}
	if repos := (Checkouts{}).Repos(set); !slices.Equal(repos, []string{"api", "libs/shared"}) {
		t.Errorf("Repos = %q", repos)
	}
}

// A sweep of a folder of repositories asks each repository for its status
// and nothing more. git was also asked for the folder's own prefix at every
// sweep, which failed every time, as the folder is in no repository.
func TestSweepOfAFolderOfReposAsksOnlyEachRepository(t *testing.T) {
	root := gittest.MultiRepo(t)
	if _, err := (Checkouts{}).Modified(root, ""); err != nil {
		t.Fatal(err)
	}
	runs := gittest.Runs(t, func() {
		if _, err := (Checkouts{}).Modified(root, ""); err != nil {
			t.Fatal(err)
		}
	})
	statuses := 0
	for _, r := range runs {
		switch {
		case strings.Contains(r, " status "):
			statuses++
		case !strings.Contains(r, " config "):
			t.Errorf("a sweep ran %s", r)
		}
	}
	if statuses != 3 {
		t.Errorf("%d statuses for 3 repositories", statuses)
	}
}

// A project folder of repositories is swept one repository at a time, each
// on its own plan. One where a change is found is swept every round while
// the others wait longer each time, a change the watcher reports has only its
// repository swept at the next round, and a session's shell command keeps
// none of them at every round.
func TestEachRepositoryOfAFolderIsSweptOnItsOwnPlan(t *testing.T) {
	f := newFixture(t)
	f.src.Folders[dir] = []string{"api", "web"}
	for _, rel := range []string{"api/a.go", "web/w.go"} {
		f.src.Commit(dir, rel, []byte("committed"))
		f.src.Put(dir, rel, []byte("committed"))
	}
	asked := func(repo string) int {
		f.src.mu.Lock()
		defer f.src.mu.Unlock()
		return f.src.Asked[key(dir, repo)]
	}
	// One round every sweepEvery for n rounds: which rounds swept each.
	rounds := func(n int, each func(i int)) (api, web []int) {
		for i := range n {
			if each != nil {
				each(i)
			}
			a, w := asked("api"), asked("web")
			f.sweepDue(context.Background(), []string{dir})
			if asked("api") > a {
				api = append(api, i)
			}
			if asked("web") > w {
				web = append(web, i)
			}
			f.now = f.now.Add(sweepEvery)
		}
		return api, web
	}
	// api changes every round; web never does.
	edit := func(i int) { f.src.Put(dir, "api/a.go", fmt.Appendf(nil, "edit %d", i)) }
	api, web := rounds(16, edit)
	if !slices.Equal(api, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}) || !slices.Equal(web, []int{0, 2, 6, 14}) {
		t.Fatalf("api swept at %v and web at %v", api, web)
	}
	if len(f.File(dir, "api/a.go")) == 0 {
		t.Fatal("api's changes were not kept")
	}
	f.Changed(dir, []string{"web/w2.go"})
	if api, web := rounds(1, nil); !slices.Equal(web, []int{0}) || !slices.Equal(api, []int{0}) {
		t.Errorf("after the watcher saw a change in web: api %v, web %v", api, web)
	}
	f.ShellStarted(dir, "s1", "call-1", proto.HistoryAuthor{Kind: proto.AuthorSession, Name: "Figs"})
	if _, web := rounds(8, nil); !slices.Equal(web, []int{1, 5}) {
		t.Errorf("while a shell command ran, web was swept at %v", web)
	}
	f.src.Folders[dir] = []string{"api"}
	rounds(1, nil)
	if _, ok := f.plans[sweepKey{dir, "web"}]; ok {
		t.Error("a repository that left the folder keeps its plan")
	}
}
