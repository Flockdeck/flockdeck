package vcs

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// Changes reads a status for each repository of a folder of them. It used
// to start git nine times for each: once for the prefix, once for the
// configuration, once for the status and six times to look for an operation
// under way. The places git keeps an operation's marks are now asked with
// the prefix.
func TestStatusStartsGitThreeTimes(t *testing.T) {
	work, _ := repos(t)
	status(t, work) // the configuration is checked at most every two seconds
	runs := gittest.Runs(t, func() { status(t, work) })
	if len(runs) > 3 {
		t.Fatalf("a status started git %d times:\n%s", len(runs), strings.Join(runs, "\n"))
	}
}

// Opening a folder of repositories tracks the branches of each. Where each
// keeps them was asked of git, once a repository, one after another; it is
// read from the .git folder each has, and is where git says it is.
func TestTrackingAFolderOfReposStartsNoGit(t *testing.T) {
	root := gittest.MultiRepo(t)
	w := NewRefWatcher(func(proto.CheckoutParams) {}, func(string) {})
	var repos []proto.Repo
	if runs := gittest.Runs(t, func() { repos = w.Track("p", root) }); len(runs) != 0 {
		t.Fatalf("tracking started git %d times:\n%s", len(runs), strings.Join(runs, "\n"))
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range repos {
		want, err := gitx.CommonDir(filepath.Join(root, filepath.FromSlash(r.Path)))
		if err != nil {
			t.Fatal(err)
		}
		if got := w.projects["p"].trees[r.Path]; got == nil || got.common != want {
			t.Errorf("%s: tracked %+v, git says %s", r.Path, got, want)
		}
	}
}
