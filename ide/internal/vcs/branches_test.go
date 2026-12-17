package vcs

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func refs(t *testing.T, dir string) proto.RefList {
	t.Helper()
	r, err := Refs(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func localNamed(r proto.RefList, name string) (proto.LocalBranch, bool) {
	i := slices.IndexFunc(r.Local, func(b proto.LocalBranch) bool { return b.Name == name })
	if i < 0 {
		return proto.LocalBranch{}, false
	}
	return r.Local[i], true
}

// The list says which branch is checked out, which ones HEAD holds whole,
// their upstreams, which are checked out in another worktree, and the remote
// branches without the remote's HEAD.
func TestTheBranchesSayWhatTheyHold(t *testing.T) {
	main, side := branched(t) // side has a commit main lacks
	git(t, main, "branch", "old")
	git(t, main, "fetch", "-q", "origin")
	git(t, main, "remote", "set-head", "origin", "main")
	r := refs(t, main)
	if r.Current != "main" || !slices.Equal(r.Remote, []string{"origin/main"}) {
		t.Fatalf("current %q, remote %v", r.Current, r.Remote)
	}
	m, _ := localNamed(r, "main")
	old, _ := localNamed(r, "old")
	s, _ := localNamed(r, "side")
	if m.Upstream != "origin/main" || old.Upstream != "" || m.Worktree != "" || !old.Merged || s.Merged {
		t.Errorf("main %+v, old %+v, side %+v", m, old, s)
	}
	if filepath.Clean(s.Worktree) != filepath.Clean(side) {
		t.Errorf("side is checked out in %q, want %q", s.Worktree, side)
	}
}

// A branch made from a commit in the log, checked out, renamed, and deleted
// once it is merged. One with commits that are not merged is refused until it
// is forced, and one that is checked out is refused either way.
func TestABranchIsMadeCheckedOutRenamedAndDeleted(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	first := git(t, work, "rev-parse", "HEAD")
	write(t, work, "a.txt", "two\n")
	commitAll(t, work, "second")
	if err := CreateBranch(ctx, work, "fix", first, true); err != nil {
		t.Fatal(err)
	}
	if st := status(t, work); st.Checkout.Branch != "fix" || st.Head != first {
		t.Fatalf("on %q at %s, want fix at %s", st.Checkout.Branch, st.Head, first)
	}
	code(t, deleted(DeleteBranch(ctx, work, "fix", true)), proto.CodeInvalid)
	if err := Switch(ctx, work, "main", false); err != nil {
		t.Fatal(err)
	}
	if err := RenameBranch(ctx, work, "fix", "fixed"); err != nil {
		t.Fatal(err)
	}
	// A branch may move under its own name, which no other branch is in the
	// way of.
	if err := RenameBranch(ctx, work, "fixed", "fixed/now"); err != nil {
		t.Fatal(err)
	}
	if err := RenameBranch(ctx, work, "fixed/now", "fixed"); err != nil {
		t.Fatal(err)
	}
	if _, err := DeleteBranch(ctx, work, "fixed", false); err != nil {
		t.Fatalf("a merged branch: %v", err)
	}
	if err := CreateBranch(ctx, work, "idea", "", false); err != nil {
		t.Fatal(err)
	}
	if st := status(t, work); st.Checkout.Branch != "main" {
		t.Fatalf("made without switching, but on %q", st.Checkout.Branch)
	}
	git(t, work, "switch", "-q", "idea")
	write(t, work, "a.txt", "idea\n")
	commitAll(t, work, "idea")
	git(t, work, "switch", "-q", "main")
	code(t, deleted(DeleteBranch(ctx, work, "idea", false)), proto.CodeConflict)
	tip := git(t, work, "rev-parse", "idea")
	gone, err := DeleteBranch(ctx, work, "idea", true)
	if err != nil {
		t.Fatal(err)
	}
	// What it was at is said, so that the branch can be made again there.
	if gone.Commit != tip || len(gone.Short) < 7 || !strings.HasPrefix(tip, gone.Short) {
		t.Fatalf("deleted at %+v, was %s", gone, tip)
	}
	if _, ok := localNamed(refs(t, work), "idea"); ok {
		t.Error("the forced delete left the branch")
	}
	// Nothing else reaches its commit now, and it is still made again there.
	if out := git(t, work, "branch", "--all", "--contains", tip); out != "" {
		t.Fatalf("the commit is still on %q", out)
	}
	if err := CreateBranch(ctx, work, "idea", gone.Commit, false); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "rev-parse", "idea"); got != tip {
		t.Fatalf("made again at %s, was %s", got, tip)
	}
}

// A remote branch checks out as a local branch of the same name that tracks it.
func TestARemoteBranchChecksOutAsATrackingBranch(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	git(t, work, "push", "-q", "origin", "main:feature")
	git(t, work, "fetch", "-q", "origin")
	// A tag of the same name, as anything that writes the repository can make,
	// does not stand in the way.
	git(t, work, "tag", "origin/feature", "HEAD")
	if err := Switch(ctx, work, "origin/feature", true); err != nil {
		t.Fatal(err)
	}
	// git shows the upstream as remotes/origin/feature while the tag is
	// there, so what it tracks is read from the branch's config.
	b, ok := localNamed(refs(t, work), "feature")
	tracks := git(t, work, "config", "branch.feature.remote") + " " + git(t, work, "config", "branch.feature.merge")
	if !ok || tracks != "origin refs/heads/feature" || status(t, work).Checkout.Branch != "feature" {
		t.Errorf("feature %+v tracks %s", b, tracks)
	}
	code(t, Switch(ctx, work, "origin/nothing", true), proto.CodeNotFound)
}

// A name git would read as an option, as HEAD, or as more than one branch is
// refused before git sees it, by every method that takes one.
func TestANameThatIsNotABranchIsRefusedEverywhere(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	for _, name := range []string{"", "-f", "--force", "@", "HEAD", "a..b", "a b", "main^", "x.lock"} {
		for what, err := range map[string]error{
			"create":    CreateBranch(ctx, work, name, "", false),
			"switch":    Switch(ctx, work, name, false),
			"remote":    Switch(ctx, work, name, true),
			"rename":    RenameBranch(ctx, work, "main", name),
			"rename of": RenameBranch(ctx, work, name, "other"),
			"delete":    deleted(DeleteBranch(ctx, work, name, true)),
			"merge":     func() error { _, err := Integrate(ctx, work, name, false); return err }(),
		} {
			if err == nil {
				t.Errorf("%s took %q", what, name)
			}
		}
	}
	if got := git(t, work, "branch", "--format=%(refname:short)"); got != "main" {
		t.Errorf("branches now: %q", got)
	}
	code(t, CreateBranch(ctx, work, "main", "", false), proto.CodeInvalid)
	code(t, CreateBranch(ctx, work, "new", "--all", false), proto.CodeInvalid)
}

// deleted is DeleteBranch's error alone.
func deleted(_ proto.BranchDeleted, err error) error { return err }

// A branch checked out in another worktree, such as a session's, is not
// switched to or deleted, and the refusal names that worktree and what to do,
// in place of git's own words.
func TestABranchInAnotherWorktreeIsRefusedByName(t *testing.T) {
	t.Parallel()
	main, side := branched(t)
	pe := code(t, Switch(ctx, main, "side", false), proto.CodeConflict)
	if want := "side is checked out in the worktree " + filepath.Base(side) + ", and a branch can be checked out in one place only. Open that worktree, or make a new branch from side"; pe.Message != want {
		t.Errorf("switch: %q, want %q", pe.Message, want)
	}
	pe = code(t, deleted(DeleteBranch(ctx, main, "side", true)), proto.CodeInvalid)
	if want := "side is checked out in the worktree " + filepath.Base(side) + "; remove that worktree, or check out another branch there, first"; pe.Message != want {
		t.Errorf("delete: %q, want %q", pe.Message, want)
	}
	pe = code(t, deleted(DeleteBranch(ctx, main, "main", true)), proto.CodeInvalid)
	if want := "main is checked out here; check out another branch first"; pe.Message != want {
		t.Errorf("delete the branch checked out here: %q, want %q", pe.Message, want)
	}
	if st := status(t, main); st.Checkout.Branch != "main" {
		t.Errorf("on %q after the refusals", st.Checkout.Branch)
	}
}

// The current branch is the one the list marks. A branch with no commit yet,
// which the list leaves out, is still current, and a detached HEAD has none.
func TestTheCurrentBranchHasNoCommitYetOrNoneWhenDetached(t *testing.T) {
	work, _ := repos(t)
	current := func() (string, string) {
		b, err := Branches(ctx, work)
		if err != nil {
			t.Fatal(err)
		}
		return b.Current, refs(t, work).Current
	}
	git(t, work, "switch", "-q", "--orphan", "fresh")
	if b, r := current(); b != "fresh" || r != "fresh" {
		t.Errorf("with no commit yet: branches say %q, refs %q, want fresh", b, r)
	}
	git(t, work, "switch", "-q", "--detach", "main")
	if b, r := current(); b != "" || r != "" {
		t.Errorf("detached: branches say %q, refs %q, want none", b, r)
	}
}
