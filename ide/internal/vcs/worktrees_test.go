package vcs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/expiry"
)

func TestWorktreesAreRemovedOnlyCleanAndMerged(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	path, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	find := func(used InUse) proto.Worktree {
		t.Helper()
		trees, err := Worktrees(ctx, work, used)
		if err != nil || len(trees) != 2 {
			t.Fatalf("%v %+v", err, trees)
		}
		return trees[1]
	}
	tree := find(nil)
	if tree.Branch != "topic" || tree.Kept != "" || !tree.Merged {
		t.Fatalf("a new tree: %+v", tree)
	}
	if got := find(func(string) bool { return true }); got.Kept == "" {
		t.Fatalf("a tree in use may be removed: %+v", got)
	}

	write(t, path, "new.txt", "x\n")
	if _, _, err := RemoveWorktree(ctx, work, tree.Path, nil, false); err == nil {
		t.Fatal("a dirty tree was removed")
	}
	git(t, path, "add", "new.txt")
	git(t, path, "commit", "-m", "work")
	if _, _, err := RemoveWorktree(ctx, work, tree.Path, nil, false); err == nil {
		t.Fatal("an unmerged tree was removed")
	}
	code(t, removeErr(RemoveWorktree(ctx, work, work, nil, false)), proto.CodeConflict)
	code(t, removeErr(RemoveWorktree(ctx, work, t.TempDir(), nil, false)), proto.CodeNotFound)

	git(t, work, "merge", "topic")
	if _, _, err := RemoveWorktree(ctx, work, tree.Path, nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the folder stayed: %v", err)
	}
}

func TestOverlapOfSharedFilesAndConflictingLines(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	write(t, work, "shared.txt", "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\n")
	write(t, work, "clash.txt", "same\n")
	git(t, work, "add", "-A")
	git(t, work, "commit", "-m", "base")
	var paths []string
	for i, branch := range []string{"a", "b"} {
		path, err := NewWorktree(ctx, work, branch)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
		// Different ends of one file merge; the same line does not.
		text := []string{
			"A\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\n",
			"one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nB\n",
		}[i]
		write(t, path, "shared.txt", text)
		write(t, path, "clash.txt", branch+"\n")
	}
	// One committed and one not: both count.
	git(t, paths[0], "commit", "-am", "a")

	trees, err := Worktrees(ctx, work, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := Forecast(ctx, work, trees)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("overlaps: %+v", got)
	}
	slices.Sort(got[0].Files)
	if !slices.Equal(got[0].Files, []string{"clash.txt", "shared.txt"}) || !slices.Equal(got[0].Conflicts, []string{"clash.txt"}) {
		t.Fatalf("overlap: %+v", got[0])
	}
}

// "merged" is read from git each time: a commit made outside the IDE in a
// merged tree makes it not merged again.
func TestMergedFollowsACommitMadeOutside(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	path, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, "a.txt", "a\n")
	git(t, path, "add", "a.txt")
	git(t, path, "commit", "-m", "a")
	git(t, work, "merge", "topic")
	merged := func() bool {
		t.Helper()
		trees, err := Worktrees(ctx, work, nil)
		if err != nil || len(trees) != 2 {
			t.Fatalf("%v %+v", err, trees)
		}
		return trees[1].Merged
	}
	if !merged() {
		t.Fatal("not merged after the merge")
	}
	write(t, path, "b.txt", "b\n")
	git(t, path, "add", "b.txt")
	git(t, path, "commit", "-m", "b")
	if merged() {
		t.Fatal("still merged after a commit made outside")
	}
}

// A commit made outside the IDE, in any working tree, is reported so that the
// Worktrees list is read again.
func TestRefWatcherSeesACommitMadeOutside(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	path, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	w := NewRefWatcher(func(r proto.CheckoutParams) { got = append(got, r.ProjectID) }, func(string) {})
	w.Track("p1", work)
	w.Track("p1", work) // a second look changes nothing
	w.Poll()
	if len(got) != 0 {
		t.Fatalf("nothing changed, but %v", got)
	}
	write(t, path, "b.txt", "b\n")
	git(t, path, "add", "b.txt")
	git(t, path, "commit", "-m", "b")
	w.Poll()
	if !slices.Equal(got, []string{"p1"}) {
		t.Fatalf("after a commit in the tree: %v", got)
	}
	w.Poll()
	if len(got) != 1 {
		t.Fatalf("reported twice: %v", got)
	}
	write(t, work, "c.txt", "c\n")
	git(t, work, "add", "c.txt")
	git(t, work, "commit", "-m", "c")
	w.Poll()
	if len(got) != 2 {
		t.Fatalf("a commit in the project folder: %v", got)
	}
	w.Forget("p1")
	git(t, work, "branch", "other")
	w.Poll()
	if len(got) != 2 {
		t.Fatalf("a forgotten project: %v", got)
	}
}

// A repository that keeps its refs in reftable has no refs/heads to look at:
// its tables.list is what changes.
func TestRefFilesSeeAReftableUpdate(t *testing.T) {
	t.Parallel()
	common := t.TempDir()
	write(t, common, "HEAD", "ref: refs/heads/.invalid\n")
	write(t, common, "reftable/tables.list", "0x01-0x01.ref\n")
	before := refFiles(common)
	write(t, common, "reftable/tables.list", "0x01-0x01.ref\n0x02-0x02.ref\n")
	if sameRefs(before, refFiles(common)) {
		t.Fatal("a reftable update was not seen")
	}
}

// A project that was closed used to be polled, and reported as changed, for as
// long as the host ran.
func TestRefWatcherDropsAClosedProject(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	var got []string
	open := true
	w := NewRefWatcher(func(r proto.CheckoutParams) { got = append(got, r.ProjectID) }, func(string) {})
	w.live = func(string) bool { return open }
	w.Track("p1", work)
	open = false
	git(t, work, "branch", "other")
	w.Poll()
	if len(got) != 0 {
		t.Fatalf("a closed project was reported: %v", got)
	}
	w.mu.Lock()
	n := len(w.projects)
	w.mu.Unlock()
	if n != 0 {
		t.Fatalf("a closed project is still watched")
	}
}

// Those that keep something for a working tree hear of its removal, and only
// once git has removed it.
func TestRemovalsHearOfARemovedTree(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	path, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	var heard []string
	removals := &Removals{}
	removals.OnRemoved(func(dir string) { heard = append(heard, dir) })
	srv := api.New(api.Options{})
	RegisterWorktrees(srv, func(proto.CheckoutParams) (string, error) { return work, nil }, nil, removals, nil)
	c := apitest.Connect(t, srv, ctx, proto.RoleOwner)
	remove := func() *proto.Error {
		return c.Call("vcs.worktrees.remove", proto.WorktreeRemoveParams{ProjectID: "p", Path: path}, nil)
	}
	write(t, path, "new.txt", "x\n")
	if remove() == nil {
		t.Fatal("a dirty tree was removed")
	}
	if len(heard) != 0 {
		t.Fatalf("a tree still there was reported removed: %v", heard)
	}
	if err := os.Remove(filepath.Join(path, "new.txt")); err != nil {
		t.Fatal(err)
	}
	if e := remove(); e != nil {
		t.Fatal(e)
	}
	if !slices.Equal(heard, []string{filepath.Clean(path)}) {
		t.Fatalf("heard %v", heard)
	}
}

// What removing a tree deletes that git does not keep: its ignored files,
// counted, sized and named, the walk bounded.
func TestTheIgnoredFilesOfATreeAreCountedBeforeItIsRemoved(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	write(t, work, ".gitignore", ".env\nbuild/\n")
	git(t, work, "add", ".gitignore")
	git(t, work, "commit", "-q", "-m", "ignore")
	path, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, ".env", "secret=1\n")
	write(t, path, "build/a.js", "aaaa")
	write(t, path, "build/deep/b.js", "bb")
	got, err := IgnoredIn(ctx, work, path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != 3 || got.Bytes != 9+4+2 || got.More || !slices.Equal(got.Paths, []string{".env", "build/"}) {
		t.Fatalf("%+v", got)
	}
	was := maxIgnoredWalk
	maxIgnoredWalk = 2
	t.Cleanup(func() { maxIgnoredWalk = was })
	if got, _ := IgnoredIn(ctx, work, path); got.Count != 2 || !got.More {
		t.Fatalf("past the cap: %+v", got)
	}
	code(t, func() error { _, err := IgnoredIn(ctx, work, t.TempDir()); return err }(), proto.CodeNotFound)
}

// A tree tells how far its branch is behind the project folder's commit, and
// how far ahead, so a session working on an old base can be seen.
func TestATreeCountsCommitsBehindAndAheadOfTheProject(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	path, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, "mine.txt", "x\n")
	commitAll(t, path, "topic work")
	for _, n := range []string{"1", "2", "3"} {
		write(t, work, "main"+n+".txt", n+"\n")
		commitAll(t, work, "main "+n)
	}
	trees, err := Worktrees(ctx, work, nil)
	if err != nil || len(trees) != 2 {
		t.Fatalf("%v %+v", err, trees)
	}
	if got := trees[1]; got.Behind != 3 || got.Ahead != 1 {
		t.Fatalf("behind %d, ahead %d: want 3 and 1", got.Behind, got.Ahead)
	}
	if trees[0].Behind != 0 || trees[0].Ahead != 0 {
		t.Fatalf("the project folder is compared with itself: %+v", trees[0])
	}
}

// A tree's branch is rebased onto the project's from the window, and a rebase
// over uncommitted work is refused, even where git is set to stash that work
// and put it back: an agent working in the tree would find its edits gone
// for the length of the rebase, or in conflict after it.
func TestARebaseOverUncommittedWorkIsRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	path, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, "mine.txt", "x\n")
	commitAll(t, path, "topic work")
	write(t, work, "main.txt", "m\n")
	commitAll(t, work, "main moves on")
	git(t, path, "config", "rebase.autoStash", "true")
	write(t, path, "mine.txt", "being edited\n")

	_, err = Integrate(ctx, path, "main", true)
	code(t, err, proto.CodeConflict)
	if read(t, path, "mine.txt") != "being edited\n" {
		t.Fatal("the uncommitted edit was touched")
	}

	git(t, path, "checkout", "--", "mine.txt")
	if res, err := Integrate(ctx, path, "main", true); err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if trees, _ := Worktrees(ctx, work, nil); trees[1].Behind != 0 || trees[1].Ahead != 1 {
		t.Fatalf("after the rebase: %+v", trees[1])
	}
}

// Clean-up after a merge removes the tree and its branch in one step. What
// would stop the branch going is asked first, so the folder is not removed
// and the branch left behind.
func TestATreeIsRemovedWithItsBranch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	path, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, "mine.txt", "x\n")
	commitAll(t, path, "topic work")
	git(t, work, "merge", "-q", "--ff-only", "topic")
	if _, _, err := RemoveWorktree(ctx, work, path, nil, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the folder is still there")
	}
	if strings.Contains(git(t, work, "branch", "--list", "topic"), "topic") {
		t.Fatal("the branch is still there")
	}

	detached, err := NewWorktree(ctx, work, "loose")
	if err != nil {
		t.Fatal(err)
	}
	git(t, detached, "checkout", "-q", "--detach")
	code(t, removeErr(RemoveWorktree(ctx, work, detached, nil, true)), proto.CodeInvalid)
	if _, err := os.Stat(detached); err != nil {
		t.Fatal("the folder went though its branch could not")
	}
}

// A branch deleted with its worktree is in the audit log, as one deleted
// from Branches is.
func TestABranchRemovedWithItsTreeIsAudited(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	path, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	tip := git(t, path, "rev-parse", "HEAD")
	var audit []string
	srv := api.New(api.Options{})
	RegisterWorktrees(srv, func(proto.CheckoutParams) (string, error) { return work, nil }, nil, &Removals{},
		func(_ context.Context, action, target string) { audit = append(audit, action+": "+target) })
	c := apitest.Connect(t, srv, ctx, proto.RoleOwner)
	if e := c.Call("vcs.worktrees.remove", proto.WorktreeRemoveParams{ProjectID: "p", Path: path, DeleteBranch: true}, nil); e != nil {
		t.Fatal(e)
	}
	if want := "delete branch: topic at " + tip + " in " + work; len(audit) != 1 || audit[0] != want {
		t.Fatalf("audit %q, want %q", audit, want)
	}
}

// A session's work that is not wanted is discarded: its tree goes with
// work not merged or not committed, and its branch with it, unmerged. The
// audit log says where the branch was, and names a commit that holds what
// was not committed: new, changed, staged and deleted files. A tree a
// session runs in, or the project folder, stays.
func TestATreesWorkIsDiscardedWithItsBranch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	path, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, "mine.txt", "x\n")
	commitAll(t, path, "topic work")
	write(t, path, "draft.txt", "not committed\n")
	write(t, path, "mine.txt", "changed\n")
	write(t, path, "staged.txt", "staged\n")
	git(t, path, "add", "staged.txt")
	if err := os.Remove(filepath.Join(path, "a.txt")); err != nil {
		t.Fatal(err)
	}
	tip := git(t, path, "rev-parse", "HEAD")
	var audit []string
	srv := api.New(api.Options{})
	inUse := true
	RegisterWorktrees(srv, func(proto.CheckoutParams) (string, error) { return work, nil }, func(string) bool { return inUse }, &Removals{},
		func(_ context.Context, action, target string) { audit = append(audit, action+": "+target) })
	c := apitest.Connect(t, srv, ctx, proto.RoleOwner)
	discard := proto.WorktreeRemoveParams{ProjectID: "p", Path: path, Discard: true}
	if e := c.Call("vcs.worktrees.remove", discard, nil); e == nil || !strings.Contains(e.Error(), "a session is running in it") {
		t.Fatalf("discarded a tree a session runs in: %v", e)
	}
	if e := c.Call("vcs.worktrees.remove", proto.WorktreeRemoveParams{ProjectID: "p", Path: work, Discard: true}, nil); e == nil {
		t.Fatal("discarded the project folder")
	}
	inUse = false
	if e := c.Call("vcs.worktrees.remove", discard, nil); e != nil {
		t.Fatal(e)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the folder is still there")
	}
	if strings.Contains(git(t, work, "branch", "--list", "topic"), "topic") {
		t.Fatal("the branch is still there")
	}
	if len(audit) != 2 || audit[1] != "discard branch: topic at "+tip+" in "+work {
		t.Fatalf("audit %q", audit)
	}
	kept, ok := strings.CutPrefix(audit[0], "discard uncommitted work: "+filepath.Clean(path)+" at ")
	kept, ref, _ := strings.Cut(kept, " in "+work+", kept as ")
	if !ok || git(t, work, "rev-parse", kept+"^") != tip {
		t.Fatalf("audit %q does not name the work on %s", audit, tip)
	}
	// A ref keeps it from git's pruning, outside the branches.
	if !strings.HasPrefix(ref, DiscardedRefs) || git(t, work, "rev-parse", ref) != kept {
		t.Fatalf("audit %q names no ref that holds %s", audit, kept)
	}
	for file, want := range map[string]string{"draft.txt": "not committed", "mine.txt": "changed", "staged.txt": "staged"} {
		if got := git(t, work, "show", kept+":"+file); got != want {
			t.Errorf("%s kept as %q", file, got)
		}
	}
	if strings.Contains(git(t, work, "ls-tree", "--name-only", kept), "a.txt") {
		t.Error("the file deleted was kept")
	}
}

// A tree whose work cannot be kept first is not discarded: here git does
// not write the tree of it in time.
func TestATreeWhoseWorkCannotBeKeptIsNotDiscarded(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	path, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, "draft.txt", "not committed\n")
	failRun(t, "write-tree")
	var audit []string
	srv := api.New(api.Options{})
	RegisterWorktrees(srv, func(proto.CheckoutParams) (string, error) { return work, nil }, func(string) bool { return false }, &Removals{},
		func(_ context.Context, action, target string) { audit = append(audit, action+": "+target) })
	c := apitest.Connect(t, srv, ctx, proto.RoleOwner)
	e := c.Call("vcs.worktrees.remove", proto.WorktreeRemoveParams{ProjectID: "p", Path: path, Discard: true}, nil)
	if e == nil || !strings.Contains(e.Error(), "nothing was discarded") {
		t.Fatalf("discarded: %v", e)
	}
	if got, err := os.ReadFile(filepath.Join(path, "draft.txt")); err != nil || string(got) != "not committed\n" {
		t.Fatalf("draft.txt is %q, %v", got, err)
	}
	if len(audit) != 0 || !strings.Contains(git(t, work, "branch", "--list", "topic"), "topic") {
		t.Fatalf("audit %q, or the branch went", audit)
	}
}

// Only a tree Flockdeck made has its work discarded: one made by hand, on a
// branch that lives on, is refused and keeps its branch. One Flockdeck made
// on no branch is discarded, and its commit is written to the audit log.
func TestOnlyATreeFlockdeckMadeIsDiscarded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	byHand := filepath.Join(t.TempDir(), "release")
	git(t, work, "worktree", "add", "-q", "-b", "release/1.x", byHand)
	write(t, byHand, "fix.txt", "x\n")
	commitAll(t, byHand, "release fix")
	made, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	write(t, made, "mine.txt", "x\n")
	commitAll(t, made, "topic work")
	git(t, made, "checkout", "-q", "--detach")
	tip := git(t, made, "rev-parse", "HEAD")
	trees, err := Worktrees(ctx, work, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range trees {
		if w.Made != (filepath.Clean(w.Path) == filepath.Clean(made)) {
			t.Fatalf("%s made %v", w.Path, w.Made)
		}
	}
	var audit []string
	srv := api.New(api.Options{})
	RegisterWorktrees(srv, func(proto.CheckoutParams) (string, error) { return work, nil }, func(string) bool { return false }, &Removals{},
		func(_ context.Context, action, target string) { audit = append(audit, action+": "+target) })
	c := apitest.Connect(t, srv, ctx, proto.RoleOwner)
	if e := c.Call("vcs.worktrees.remove", proto.WorktreeRemoveParams{ProjectID: "p", Path: byHand, Discard: true}, nil); e == nil || !strings.Contains(e.Error(), "not made by Flockdeck") {
		t.Fatalf("discarded a tree made by hand: %v", e)
	}
	if _, err := os.Stat(byHand); err != nil || !strings.Contains(git(t, work, "branch", "--list", "release/1.x"), "release/1.x") {
		t.Fatal("the tree made by hand or its branch went")
	}
	if e := c.Call("vcs.worktrees.remove", proto.WorktreeRemoveParams{ProjectID: "p", Path: made, Discard: true}, nil); e != nil {
		t.Fatal(e)
	}
	want := "discard detached tree: " + filepath.Clean(made) + " at " + tip + " in " + work + ", kept as "
	if len(audit) != 1 || !strings.HasPrefix(audit[0], want) || git(t, work, "rev-parse", strings.TrimPrefix(audit[0], want)) != tip {
		t.Fatalf("audit %q, want %q and a ref at %s", audit, want, tip)
	}
}

// The ref of a discarded tree goes once it is older than DiscardedKeep, and
// a prune expiry.Confirm before found it so too; a newer one, and a ref of
// another name, stay.
func TestTheRefsOfDiscardedTreesGoAfterAMonth(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	now := time.Now()
	old := discardedRef("old tree", now.Add(-DiscardedKeep-expiry.Confirm-time.Hour))
	recent := discardedRef("recent", now.Add(-time.Hour))
	other := DiscardedRefs + "by-hand"
	for _, r := range []string{old, recent, other} {
		git(t, work, "update-ref", r, "HEAD")
	}
	all := git(t, work, "for-each-ref", "--format=%(refname)", DiscardedRefs)
	if err := PruneDiscarded(ctx, work, now.Add(-expiry.Confirm)); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "for-each-ref", "--format=%(refname)", DiscardedRefs); got != all {
		t.Fatalf("the first prune to find it old took %q", got)
	}
	if err := PruneDiscarded(ctx, work, now); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "for-each-ref", "--format=%(refname)", DiscardedRefs); got != other+"\n"+recent && got != recent+"\n"+other {
		t.Fatalf("refs left: %q", got)
	}
	if strings.Contains(old, " ") {
		t.Errorf("a ref named %q", old)
	}
}

// removeErr is the error of a RemoveWorktree call.
func removeErr(_ string, _ proto.BranchDeleted, err error) error { return err }

// The merge order says which branch merges into the project's cleanly now,
// and which branches that merge cleanly now would conflict once it lands.
func TestTheMergeOrderSaysWhatEachLandingBreaks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	write(t, work, "shared.txt", "one\ntwo\nthree\n")
	write(t, work, "late.txt", "base\n")
	commitAll(t, work, "base")
	paths := map[string]string{}
	for _, name := range []string{"alpha", "beta", "calm", "late"} {
		p, err := NewWorktree(ctx, work, name)
		if err != nil {
			t.Fatal(err)
		}
		paths[name] = p
	}
	write(t, paths["alpha"], "shared.txt", "ALPHA\ntwo\nthree\n")
	commitAll(t, paths["alpha"], "alpha")
	write(t, paths["beta"], "shared.txt", "BETA\ntwo\nthree\n")
	commitAll(t, paths["beta"], "beta")
	write(t, paths["calm"], "own.txt", "calm\n")
	commitAll(t, paths["calm"], "calm")
	write(t, paths["late"], "late.txt", "late\n")
	commitAll(t, paths["late"], "late")
	write(t, work, "late.txt", "main moved on\n")
	commitAll(t, work, "main")

	trees, err := Worktrees(ctx, work, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, order, err := Forecast(ctx, work, trees)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]proto.MergeOrder{}
	for _, o := range order {
		got[o.Path] = o
	}
	if len(got) != 4 {
		t.Fatalf("order: %+v", order)
	}
	alpha := got[paths["alpha"]]
	if !alpha.Clean || len(alpha.Breaks) != 1 || alpha.Breaks[0].Path != paths["beta"] || !slices.Equal(alpha.Breaks[0].Files, []string{"shared.txt"}) {
		t.Fatalf("alpha: %+v", alpha)
	}
	if beta := got[paths["beta"]]; !beta.Clean || len(beta.Breaks) != 1 || beta.Breaks[0].Path != paths["alpha"] {
		t.Fatalf("beta: %+v", beta)
	}
	if calm := got[paths["calm"]]; !calm.Clean || len(calm.Breaks) != 0 {
		t.Fatalf("calm: %+v", calm)
	}
	if late := got[paths["late"]]; late.Clean || len(late.Breaks) != 0 {
		t.Fatalf("late: %+v", late)
	}
}

// When the folder goes but git keeps the branch, those that keep something
// for the folder still hear it went, and no branch delete is audited.
func TestAFolderRemovedWhoseBranchStaysIsStillReported(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	path, err := NewWorktree(ctx, work, "topic")
	if err != nil {
		t.Fatal(err)
	}
	// A lock on the branch's ref makes git refuse to delete it.
	common := git(t, work, "rev-parse", "--git-common-dir")
	if !filepath.IsAbs(common) {
		common = filepath.Join(work, common)
	}
	if err := os.WriteFile(filepath.Join(common, "refs", "heads", "topic.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var heard, audit []string
	removals := &Removals{}
	removals.OnRemoved(func(dir string) { heard = append(heard, dir) })
	srv := api.New(api.Options{})
	RegisterWorktrees(srv, func(proto.CheckoutParams) (string, error) { return work, nil }, nil, removals,
		func(_ context.Context, action, target string) { audit = append(audit, action+": "+target) })
	c := apitest.Connect(t, srv, ctx, proto.RoleOwner)
	e := c.Call("vcs.worktrees.remove", proto.WorktreeRemoveParams{ProjectID: "p", Path: path, DeleteBranch: true}, nil)
	if e == nil || !strings.Contains(e.Message, "was kept") {
		t.Fatalf("error %v", e)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the folder is still there")
	}
	if len(heard) != 1 || heard[0] != filepath.Clean(path) {
		t.Fatalf("heard %v", heard)
	}
	if len(audit) != 0 {
		t.Fatalf("audited %v", audit)
	}
}

// A clock set a month forward, and back before the next start, deletes no
// discarded tree's ref: each holds the only copy of that tree's work.
func TestAClockSetForwardDeletesNoDiscardedWork(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	now := time.Now()
	ref := discardedRef("tree", now.Add(-time.Hour))
	git(t, work, "update-ref", ref, "HEAD")
	jumped := now.AddDate(0, 2, 0)
	for _, at := range []time.Time{jumped, jumped.Add(time.Hour), now, now.Add(expiry.Confirm)} {
		if err := PruneDiscarded(ctx, work, at); err != nil {
			t.Fatal(err)
		}
	}
	if got := git(t, work, "for-each-ref", "--format=%(refname)", DiscardedRefs); got != ref {
		t.Fatalf("refs left: %q", got)
	}
}
