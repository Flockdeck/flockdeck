package vcs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

func stashes(t *testing.T, dir string) []proto.Stash {
	t.Helper()
	l, err := Stashes(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	return l.Stashes
}

// Changes are put aside with a message, newest first, and brought back by id:
// popped, which drops the stash, or applied, which keeps it. Untracked files
// go only when asked for.
func TestChangesAreStashedAndBroughtBack(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	code(t, Stash(ctx, work, "", false, nil), proto.CodeConflict)
	write(t, work, "new.txt", "untracked\n")
	code(t, Stash(ctx, work, "", false, nil), proto.CodeConflict) // untracked only, not asked for
	write(t, work, "a.txt", "first\n")
	if err := Stash(ctx, work, "first try", false, nil); err != nil {
		t.Fatal(err)
	}
	if read(t, work, "a.txt") != "one\n" || read(t, work, "new.txt") != "untracked\n" {
		t.Fatal("the stash took the wrong files")
	}
	write(t, work, "a.txt", "second\n")
	if err := Stash(ctx, work, "", true, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(work, "new.txt")); err == nil {
		t.Fatal("an untracked file asked for stayed")
	}
	code(t, Stash(ctx, work, "two\nlines", false, nil), proto.CodeInvalid)
	list := stashes(t, work)
	if len(list) != 2 || list[1].Message != "On main: first try" || list[0].Date == "" {
		t.Fatalf("%+v", list)
	}
	first, second := list[1].ID, list[0].ID
	if res, err := Unstash(ctx, work, first, true); err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if read(t, work, "a.txt") != "first\n" || len(stashes(t, work)) != 2 {
		t.Fatal("apply did not bring it back, or dropped it")
	}
	git(t, work, "checkout", "--", "a.txt")
	if _, err := Unstash(ctx, work, second, false); err != nil {
		t.Fatal(err)
	}
	if read(t, work, "new.txt") != "untracked\n" || !slices.Equal(ids(stashes(t, work)), []string{first}) {
		t.Fatal("pop did not bring it back, or kept it")
	}
	dropped, err := DropStash(ctx, work, first)
	if err != nil {
		t.Fatal(err)
	}
	_, err = DropStash(ctx, work, first)
	code(t, err, proto.CodeNotFound)

	// What the drop returns puts the stash back as it was, once.
	if dropped.Commit != first || dropped.Message != "On main: first try" {
		t.Fatalf("dropped %+v", dropped)
	}
	if err := RestoreStash(ctx, work, dropped.Commit, dropped.Message); err != nil {
		t.Fatal(err)
	}
	if list := stashes(t, work); len(list) != 1 || list[0].ID != first || list[0].Message != "On main: first try" {
		t.Fatalf("restored as %+v", list)
	}
	code(t, RestoreStash(ctx, work, first, dropped.Message), proto.CodeConflict)
}

// Only a stash git still has, named in full, goes back on the list.
func TestOnlyAStashIsRestored(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	head := git(t, work, "rev-parse", "HEAD")
	code(t, RestoreStash(ctx, work, head, "On main: x"), proto.CodeInvalid)      // a commit, not a stash
	code(t, RestoreStash(ctx, work, head[:12], "On main: x"), proto.CodeInvalid) // not in full
	code(t, RestoreStash(ctx, work, strings.Repeat("e", len(head)), "x"), proto.CodeNotFound)
	code(t, RestoreStash(ctx, work, head, "two\nlines"), proto.CodeInvalid)
	if len(stashes(t, work)) != 0 {
		t.Fatal("a refused restore stored something")
	}
}

func ids(list []proto.Stash) []string {
	var out []string
	for _, s := range list {
		out = append(out, s.ID)
	}
	return out
}

// A pop that conflicts leaves the conflict to resolve and keeps the stash.
func TestAConflictedPopKeepsTheStash(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "a.txt", "stashed\n")
	if err := Stash(ctx, work, "", false, nil); err != nil {
		t.Fatal(err)
	}
	write(t, work, "a.txt", "committed\n")
	commitAll(t, work, "meanwhile")
	id := stashes(t, work)[0].ID
	res, err := Unstash(ctx, work, id, false)
	if err != nil || len(res.Conflicts) != 1 || res.Conflicts[0].Path != "a.txt" {
		t.Fatal(res, err)
	}
	if len(stashes(t, work)) != 1 {
		t.Error("the stash was dropped though it did not apply")
	}
}

// A checkout that is a subfolder of its repository stashes its own changes
// and leaves the rest of the repository's alone.
func TestASubfolderStashesOnlyItsOwnChanges(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "sub/s.txt", "one\n")
	commitAll(t, work, "sub")
	write(t, work, "sub/s.txt", "mine\n")
	write(t, work, "a.txt", "not mine\n")
	if err := Stash(ctx, filepath.Join(work, "sub"), "", false, nil); err != nil {
		t.Fatal(err)
	}
	if read(t, work, "sub/s.txt") != "one\n" || read(t, work, "a.txt") != "not mine\n" {
		t.Error("the stash took more than the subfolder's changes")
	}
}

// Before a switch writes the checkout over, the history keeps the files it may
// change: those with changes and those that differ on the other branch. A
// watch device is not told what is under way beyond a merge.
func TestASwitchKeepsWhatItWritesOverAndWatchersSeeNothingNew(t *testing.T) {
	t.Parallel()
	work, _ := diverged(t, "", "theirs\n")
	write(t, work, "c.txt", "mine\n")
	srv := api.New(api.Options{})
	h := &gitHistory{before: map[string]string{}}
	Register(srv, func(proto.CheckoutParams) (string, error) { return work, nil }, h, nil, nil)
	owner := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	if e := owner.Call("vcs.switch", proto.SwitchParams{Branch: "other"}, nil); e != nil {
		t.Fatal(e)
	}
	for _, f := range []string{"a.txt", "b.txt", "c.txt"} {
		if _, kept := h.before[f]; !kept {
			t.Errorf("%s was not kept first: %v", f, h.before)
		}
	}
	git(t, work, "switch", "-q", "main")
	write(t, work, "a.txt", "ours\n")
	commitAll(t, work, "ours")
	if _, err := CherryPick(ctx, work, "other"); err != nil {
		t.Fatal(err)
	}
	var seen proto.StatusResult
	watch := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	if e := watch.Call("vcs.status", proto.CheckoutParams{}, &seen); e != nil {
		t.Fatal(e)
	}
	if seen.Operation != "" || seen.MergeMessage != "" {
		t.Errorf("a watcher was told %q, %q", seen.Operation, seen.MergeMessage)
	}
	if e := owner.Call("vcs.status", proto.CheckoutParams{}, &seen); e != nil || seen.Operation != proto.OperationCherryPick {
		t.Errorf("the owner was told %q (%v)", seen.Operation, e)
	}
}

// Only the files named are put aside; a path outside the checkout or one
// with nothing to stash is refused.
func TestStashOfPickedFiles(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "a.txt", "changed a\n")
	write(t, work, "old name.txt", "changed b\n")
	code(t, Stash(ctx, work, "", false, []string{"../a.txt"}), proto.CodeInvalid)
	write(t, work, "new.txt", "untracked\n")
	code(t, Stash(ctx, work, "", false, []string{"new.txt"}), proto.CodeConflict)
	if err := Stash(ctx, work, "just a", false, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	if read(t, work, "a.txt") != "one\n" || read(t, work, "old name.txt") != "changed b\n" {
		t.Fatal("the stash took the wrong files")
	}
}

// A stash applied to a new branch made at the commit it was made on, which
// it is dropped from; a bad name or a stash that is gone is refused.
func TestStashToANewBranch(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	base := git(t, work, "rev-parse", "HEAD")
	write(t, work, "a.txt", "stashed\n")
	if err := Stash(ctx, work, "", false, nil); err != nil {
		t.Fatal(err)
	}
	id := stashes(t, work)[0].ID
	write(t, work, "a.txt", "moved on\n")
	commitAll(t, work, "later")
	for _, name := range []string{"-x", "bad..name", ""} {
		_, err := StashBranch(ctx, work, id, name)
		code(t, err, proto.CodeInvalid)
	}
	if _, err := StashBranch(ctx, work, id, "from-stash"); err != nil {
		t.Fatal(err)
	}
	if git(t, work, "branch", "--show-current") != "from-stash" || git(t, work, "rev-parse", "HEAD") != base || read(t, work, "a.txt") != "stashed\n" || len(stashes(t, work)) != 0 {
		t.Fatal("the stash was not applied on its own commit, or was kept")
	}
	_, err := StashBranch(ctx, work, id, "again")
	code(t, err, proto.CodeNotFound)
}
