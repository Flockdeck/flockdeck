package vcs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

// twenty is twenty numbered lines, with line i replaced by with[i].
func twenty(with map[int]string) string {
	var b strings.Builder
	for i := 1; i <= 20; i++ {
		if s, ok := with[i]; ok {
			b.WriteString(s + "\n")
		} else {
			fmt.Fprintf(&b, "%d\n", i)
		}
	}
	return b.String()
}

// An agent's committed change can be undone one hunk at a time, from the
// branch's diff: the hunk is taken back out of the file in the worktree, as a
// change the agent sees, and nothing else moves.
func TestAHunkOfABranchIsUndoneInItsWorktree(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	write(t, main, "n.txt", twenty(nil))
	into := commitAll(t, main, "twenty")
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "n.txt", twenty(map[int]string{2: "two by the agent", 15: "fifteen by the agent"}))
	head := commitAll(t, side, "agent")
	second := " 12\n 13\n 14\n-15\n+fifteen by the agent\n 16\n 17\n 18"
	undo := proto.UndoHunkParams{CheckoutParams: proto.CheckoutParams{Checkout: side}, Path: "n.txt", Into: into, Commit: head, Hunk: 1, Lines: second}

	if err := UndoHunk(ctx, side, undo); err != nil {
		t.Fatal(err)
	}
	if got := read(t, side, "n.txt"); got != twenty(map[int]string{2: "two by the agent"}) {
		t.Fatalf("n.txt is\n%s", got)
	}
	if got := git(t, side, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("the index changed: %q", got)
	}
	if got := git(t, side, "rev-parse", "HEAD"); got != head {
		t.Fatal("the branch moved")
	}

	// Now the file has a change of its own, so nothing more is undone in it.
	code(t, UndoHunk(ctx, side, proto.UndoHunkParams{Path: "n.txt", Into: into, Commit: head, Hunk: 0, Lines: " 1\n-2\n+two by the agent\n 3\n 4\n 5"}), proto.CodeConflict)
}

// What was shown must still be what is there: the branch's commit, and the
// hunk's lines.
func TestAHunkIsUndoneOnlyAsItWasShown(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	write(t, main, "n.txt", twenty(nil))
	into := commitAll(t, main, "twenty")
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "n.txt", twenty(map[int]string{15: "fifteen by the agent"}))
	head := commitAll(t, side, "agent")
	hunk := " 12\n 13\n 14\n-15\n+fifteen by the agent\n 16\n 17\n 18"
	p := proto.UndoHunkParams{Path: "n.txt", Into: into, Commit: head, Hunk: 0, Lines: hunk}

	moved := p
	moved.Commit = into
	code(t, UndoHunk(ctx, side, moved), proto.CodeConflict)
	other := p
	other.Lines = " 12\n-13\n+thirteen"
	code(t, UndoHunk(ctx, side, other), proto.CodeConflict)
	none := p
	none.Hunk = 3
	code(t, UndoHunk(ctx, side, none), proto.CodeConflict)
	if read(t, side, "n.txt") != twenty(map[int]string{15: "fifteen by the agent"}) {
		t.Fatal("a refused undo changed the file")
	}
}

// Through the channel: the file's version before is kept in local history,
// and a Watch device cannot undo anything.
func TestUndoingAHunkIsKeptInHistoryAndRefusedToWatchers(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	write(t, main, "n.txt", twenty(nil))
	into := commitAll(t, main, "twenty")
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	agent := twenty(map[int]string{15: "fifteen by the agent"})
	write(t, side, "n.txt", agent)
	head := commitAll(t, side, "agent")
	srv := api.New(api.Options{})
	h := &gitHistory{before: map[string]string{}}
	Register(srv, func(proto.CheckoutParams) (string, error) { return side, nil }, h, nil, nil)
	p := proto.UndoHunkParams{Path: "n.txt", Into: into, Commit: head, Hunk: 0, Lines: " 12\n 13\n 14\n-15\n+fifteen by the agent\n 16\n 17\n 18"}

	watch := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	if e := watch.Call("vcs.undoHunk", p, nil); e == nil || e.Code != proto.CodeForbidden {
		t.Fatalf("a watcher was let undo: %v", e)
	}
	owner := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	if e := owner.Call("vcs.undoHunk", p, nil); e != nil {
		t.Fatal(e)
	}
	if h.before["n.txt"] != agent {
		t.Fatalf("history kept %q", h.before["n.txt"])
	}
	if read(t, side, "n.txt") != twenty(nil) {
		t.Fatal("the hunk was not undone")
	}
}

// A file the branch renamed and edited is shown as the rename, and a hunk of
// it is undone in the file at its new name: the name stays as the agent made
// it. The hunk the preview shows is the one the host checks.
func TestAHunkOfARenamedFileIsUndoneAtItsNewName(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	write(t, main, "n.txt", twenty(nil))
	into := commitAll(t, main, "twenty")
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	git(t, side, "mv", "n.txt", "moved.txt")
	write(t, side, "moved.txt", twenty(map[int]string{15: "fifteen by the agent"}))
	head := commitAll(t, side, "agent")

	s, err := MergePreview(ctx, side, main)
	if err != nil || !strings.Contains(s.Diff, "rename to moved.txt") {
		t.Fatalf("the preview does not show the rename: %v\n%s", err, s.Diff)
	}
	shown, ok := hunkPatch(s.Diff, 0)
	if !ok {
		t.Fatalf("no hunk in\n%s", s.Diff)
	}
	if err := UndoHunk(ctx, side, proto.UndoHunkParams{Path: "moved.txt", Into: into, Commit: head, Hunk: 0, Lines: hunkBody(shown)}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, side, "moved.txt"); got != twenty(nil) {
		t.Fatalf("moved.txt is\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(side, "n.txt")); !os.IsNotExist(err) {
		t.Fatal("the undo moved the file back to its old name")
	}
}

// A hunk of a link's diff is refused: undone, it would write a link to the
// target the base had. The link is made in the index, which any system allows.
func TestAHunkOfALinkIsNotUndone(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	link := func(dir, to string) {
		f := filepath.Join(t.TempDir(), "target")
		if err := os.WriteFile(f, []byte(to), 0o600); err != nil {
			t.Fatal(err)
		}
		id := git(t, dir, "hash-object", "-w", f)
		git(t, dir, "update-index", "--add", "--cacheinfo", "120000,"+id+",link")
		git(t, dir, "commit", "-qm", "link to "+to)
	}
	link(main, "a.txt")
	into := git(t, main, "rev-parse", "HEAD")
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	link(side, "elsewhere")
	git(t, side, "reset", "-q", "--hard")
	head := git(t, side, "rev-parse", "HEAD")
	p := proto.UndoHunkParams{Path: "link", Into: into, Commit: head, Hunk: 0, Lines: "-a.txt\n+elsewhere"}
	code(t, UndoHunk(ctx, side, p), proto.CodeInvalid)
	if got := git(t, side, "status", "--porcelain"); got != "" {
		t.Fatalf("the link was touched: %q", got)
	}
}

// A hunk in Flockdeck's own state folder is not found, as everywhere else.
func TestAHunkInTheStateFolderIsNotUndone(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	write(t, main, "state/n.txt", twenty(nil))
	into := commitAll(t, main, "state")
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "state/n.txt", twenty(map[int]string{15: "fifteen by the agent"}))
	head := commitAll(t, side, "agent")
	files.Protect(filepath.Join(side, "state"))
	defer files.Protect(filepath.Join(side, "nothing"))
	p := proto.UndoHunkParams{Path: "state/n.txt", Into: into, Commit: head, Hunk: 0, Lines: " 12\n 13\n 14\n-15\n+fifteen by the agent\n 16\n 17\n 18"}
	code(t, UndoHunk(ctx, side, p), proto.CodeNotFound)
}

// Commits are named in full: a branch the agent names after a short id
// cannot stand in for the base or the commit shown.
func TestUndoNamesCommitsInFull(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	write(t, main, "n.txt", twenty(nil))
	into := commitAll(t, main, "twenty")
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "n.txt", twenty(map[int]string{15: "fifteen by the agent"}))
	head := commitAll(t, side, "agent")
	lines := " 12\n 13\n 14\n-15\n+fifteen by the agent\n 16\n 17\n 18"
	git(t, side, "branch", into[:7], head)
	code(t, UndoHunk(ctx, side, proto.UndoHunkParams{Path: "n.txt", Into: into[:7], Commit: head, Lines: lines}), proto.CodeInvalid)
	code(t, UndoHunk(ctx, side, proto.UndoHunkParams{Path: "n.txt", Into: into, Commit: head[:7], Lines: lines}), proto.CodeInvalid)
	if err := UndoHunk(ctx, side, proto.UndoHunkParams{Path: "n.txt", Into: into, Commit: head, Lines: lines}); err != nil {
		t.Fatal(err)
	}
}

// In a checkout that is a subfolder of its repository, the hunk the preview
// shows is undone in the file there. The preview names files from the top of
// the repository, as git apply reads them; the undo takes the name as shown.
func TestAHunkIsUndoneInASubfolderCheckout(t *testing.T) {
	t.Parallel()
	main, _ := repos(t)
	write(t, main, "sub/n.txt", twenty(nil))
	into := commitAll(t, main, "twenty")
	// Asked to, git would name the diff's files from the subfolder.
	git(t, main, "config", "diff.relative", "true")
	side := filepath.Join(t.TempDir(), "side")
	git(t, main, "worktree", "add", "-q", "-b", "side", side)
	write(t, side, "sub/n.txt", twenty(map[int]string{15: "fifteen by the agent"}))
	head := commitAll(t, side, "agent")
	sub := filepath.Join(side, "sub")

	s, err := MergePreview(ctx, sub, main)
	if err != nil || !strings.Contains(s.Diff, "diff --git a/sub/n.txt b/sub/n.txt") {
		t.Fatalf("the preview does not name the file from the top: %v\n%+v", err, s)
	}
	shown, _ := hunkPatch(s.Diff, 0)
	// A change of its own in the file is seen from the subfolder too.
	write(t, sub, "n.txt", twenty(map[int]string{15: "fifteen by the agent", 2: "mine"}))
	code(t, UndoHunk(ctx, sub, proto.UndoHunkParams{Path: "sub/n.txt", Into: into, Commit: head, Hunk: 0, Lines: hunkBody(shown)}), proto.CodeConflict)
	git(t, side, "checkout", "--", ".")
	if err := UndoHunk(ctx, sub, proto.UndoHunkParams{Path: "sub/n.txt", Into: into, Commit: head, Hunk: 0, Lines: hunkBody(shown)}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, sub, "n.txt"); got != twenty(nil) {
		t.Fatalf("n.txt is\n%s", got)
	}
}

// git exits 0 for a patch whose paths lie outside the folder it runs in; an
// apply that changed nothing is an error, not success.
func TestAnApplyThatChangesNothingFails(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "sub/s.txt", "s\n")
	commitAll(t, work, "sub")
	write(t, work, "a.txt", "changed\n")
	patch := git(t, work, "diff", "--", "a.txt") + "\n"
	git(t, work, "checkout", "--", ".")
	code(t, applyChanging(ctx, filepath.Join(work, "sub"), "a.txt", patch, "apply", "-"), proto.CodeConflict)
	if read(t, work, "a.txt") != "one\n" {
		t.Fatal("a.txt changed")
	}
	if err := applyChanging(ctx, work, "a.txt", patch, "apply", "-"); err != nil || read(t, work, "a.txt") != "changed\n" {
		t.Fatalf("an apply that changed the file failed: %v", err)
	}
}
