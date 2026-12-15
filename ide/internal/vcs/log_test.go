package vcs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

func commitAll(t *testing.T, dir, message string) string {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", message)
	return git(t, dir, "rev-parse", "HEAD")
}

func subjects(t *testing.T, r proto.LogResult) []string {
	t.Helper()
	var s []string
	for _, c := range r.Commits {
		s = append(s, c.Subject)
	}
	return s
}

func readLog(t *testing.T, dir string, p proto.LogParams) proto.LogResult {
	t.Helper()
	r, err := Log(ctx, dir, p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestLogPagesStayPutWhenTheBranchMoves(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	for _, m := range []string{"second", "third", "fourth"} {
		write(t, work, "a.txt", m+"\n")
		commitAll(t, work, m)
	}
	page := readLog(t, work, proto.LogParams{Limit: 2})
	if got := subjects(t, page); !slices.Equal(got, []string{"fourth", "third"}) || page.Next == "" {
		t.Fatalf("first page %q, next %q", got, page.Next)
	}
	c := page.Commits[0]
	if c.Author == "" || !strings.Contains(c.Email, "@") || !strings.Contains(c.Date, "T") || len(c.Parents) != 1 || len(c.ID) != 40 {
		t.Errorf("commit %+v", c)
	}
	write(t, work, "a.txt", "fifth\n")
	commitAll(t, work, "fifth")
	rest := readLog(t, work, proto.LogParams{Limit: 2, Cursor: page.Next})
	if got := subjects(t, rest); !slices.Equal(got, []string{"second", "first"}) || rest.Next != "" {
		t.Errorf("second page %q, next %q", got, rest.Next)
	}
	if first := rest.Commits[1]; len(first.Parents) != 0 || first.Parents == nil {
		t.Errorf("the first commit has parents %#v", first.Parents)
	}
}

func TestLogOfAFileFollowsItsRenames(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "old name.txt", "moved\nfile\nkeeps\nits\nlines\nand one more\n")
	commitAll(t, work, "grow")
	git(t, work, "mv", "old name.txt", "new name.txt")
	commitAll(t, work, "rename")
	write(t, work, "a.txt", "elsewhere\n")
	commitAll(t, work, "unrelated")
	got := subjects(t, readLog(t, work, proto.LogParams{Path: "new name.txt"}))
	if !slices.Equal(got, []string{"rename", "grow", "first"}) {
		t.Errorf("history of a renamed file %q", got)
	}
}

func TestLogOfABranch(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	git(t, work, "switch", "-qc", "side")
	write(t, work, "a.txt", "side\n")
	commitAll(t, work, "on side")
	git(t, work, "switch", "-q", "main")
	if got := subjects(t, readLog(t, work, proto.LogParams{Ref: "side"})); !slices.Equal(got, []string{"on side", "first"}) {
		t.Errorf("log of side %q", got)
	}
	for _, c := range []struct {
		p    proto.LogParams
		want proto.Code
	}{
		{proto.LogParams{Ref: "main..side"}, proto.CodeInvalid},
		{proto.LogParams{Ref: "--all"}, proto.CodeInvalid},
		{proto.LogParams{Ref: "HEAD~1"}, proto.CodeInvalid},
		{proto.LogParams{Ref: "nothing"}, proto.CodeNotFound},
		{proto.LogParams{Limit: proto.MaxLogLimit + 1}, proto.CodeInvalid},
		{proto.LogParams{Cursor: "x:1"}, proto.CodeInvalid},
		// A cursor no page could have given, which would walk the history for nothing.
		{proto.LogParams{Cursor: strings.Repeat("a", 40) + ":" + strconv.Itoa(maxLogSkip+1)}, proto.CodeInvalid},
		{proto.LogParams{Path: "../out"}, proto.CodeInvalid},
	} {
		_, err := Log(ctx, work, c.p)
		code(t, err, c.want)
	}
}

func TestLogBeforeTheFirstCommitIsEmpty(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	r := readLog(t, dir, proto.LogParams{})
	if r.Commits == nil || len(r.Commits) != 0 || r.Next != "" {
		t.Errorf("log of a new repository %+v", r)
	}
}

func TestLogOfASubfolderCheckoutListsItsOwnCommits(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "sub/in.txt", "in\n")
	commitAll(t, work, "inside")
	write(t, work, "a.txt", "outside\n")
	commitAll(t, work, "outside")
	got := subjects(t, readLog(t, filepath.Join(work, "sub"), proto.LogParams{}))
	if !slices.Equal(got, []string{"inside"}) {
		t.Errorf("log of a subfolder %q", got)
	}
}

// A commit's subject and message are anybody's text. Ones that hold the bytes
// a log could be split on neither make up commits nor hide real ones.
func TestACommitMessageCannotForgeOrHideCommits(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	forged := strings.Repeat("ab", 20)
	subject := "x\x1e" + forged + "\x1f\x1fEve\x1fe@x\x1f2020-01-01T00:00:00Z\x1fforged"
	write(t, work, "a.txt", "two\n")
	id := commitAll(t, work, subject)
	r := readLog(t, work, proto.LogParams{})
	for _, c := range r.Commits {
		if c.ID == forged || c.Subject == "forged" {
			t.Fatalf("the log holds a made-up commit: %+v", c)
		}
	}
	if len(r.Commits) == 0 || r.Commits[0].ID != id || r.Commits[0].Subject != subject {
		t.Errorf("the newest commit is %+v, want %s with its whole subject", r.Commits[0], id)
	}

	write(t, work, "a.txt", "three\n")
	id = commitAll(t, work, "plain\n\nA body with \x1e and \x1f in it.")
	d, err := Show(ctx, work, id)
	if err != nil || d.ID != id || !strings.Contains(d.Body, "\x1e and \x1f") {
		t.Errorf("Show = %+v, %v", d, err)
	}
}

func TestShowListsACommitsFilesAndDiffs(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	first := git(t, work, "rev-parse", "HEAD")
	write(t, work, "a.txt", "two\n")
	git(t, work, "mv", "old name.txt", "renamed.txt")
	id := commitAll(t, work, "change things\n\nWhy they changed.")
	d, err := Show(ctx, work, id[:10])
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != id || d.Subject != "change things" || !strings.Contains(d.Body, "Why they changed.") {
		t.Errorf("commit %+v", d)
	}
	want := []proto.CommitFile{{Path: "a.txt", Status: "M"}, {Path: "renamed.txt", From: "old name.txt", Status: "R"}}
	if !slices.Equal(d.Files, want) {
		t.Errorf("files %+v, want %+v", d.Files, want)
	}
	diff, err := CommitDiff(ctx, work, id, "a.txt")
	if err != nil || !strings.Contains(diff.Diff, "-one\n+two") {
		t.Errorf("diff of a.txt in the commit: %v %q", err, diff.Diff)
	}
	if diff, err := CommitDiff(ctx, work, id, "renamed.txt"); err != nil || !strings.Contains(diff.Diff, "rename from old name.txt") {
		t.Errorf("diff of a rename: %v %q", err, diff.Diff)
	}
	// The first commit is compared with nothing.
	if diff, err := CommitDiff(ctx, work, first, "a.txt"); err != nil || !strings.Contains(diff.Diff, "+one") {
		t.Errorf("diff in the first commit: %v %q", err, diff.Diff)
	}
	if diff, err := CommitDiff(ctx, work, id, "untouched.txt"); err != nil || diff.Diff != "" {
		t.Errorf("a path the commit did not change: %v %q", err, diff.Diff)
	}
	for _, rev := range []string{"HEAD", "--all", "zz"} {
		_, err := Show(ctx, work, rev)
		code(t, err, proto.CodeInvalid)
	}
	_, err = Show(ctx, work, strings.Repeat("0", 40))
	code(t, err, proto.CodeNotFound)
}

// A device that can only watch lists the branches, to pick whose log it
// reads, and still changes nothing.
func TestAWatchDeviceListsTheBranches(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	git(t, work, "branch", "side")
	srv := api.New(api.Options{})
	Register(srv, func(proto.CheckoutParams) (string, error) { return work, nil }, &gitHistory{before: map[string]string{}}, nil, nil)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	var b proto.BranchList
	if e := c.Call("vcs.branches", proto.ProjectParams{ProjectID: "p"}, &b); e != nil {
		t.Fatal(e)
	}
	if b.Current != "main" || !slices.Equal(b.Branches, []string{"main", "side"}) {
		t.Errorf("branches %+v", b)
	}
	if e := c.Call("vcs.revert", proto.PathsParams{Paths: []string{"a.txt"}}, nil); e == nil || e.Code != proto.CodeForbidden {
		t.Errorf("a watch device reverted a file: %v", e)
	}
}

func TestLogFiltersByAuthorAndText(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "b.txt", "b\n")
	git(t, work, "add", "-A")
	git(t, work, "commit", "-m", "Fix the [parser]", "--author=Grace Hopper <grace@example.com>")
	write(t, work, "c.txt", "c\n")
	commitAll(t, work, "fix the lexer")
	subjects := func(p proto.LogParams) []string {
		t.Helper()
		res, err := Log(ctx, work, p)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range res.Commits {
			out = append(out, c.Subject)
		}
		return out
	}
	if got := subjects(proto.LogParams{Author: "grace"}); !slices.Equal(got, []string{"Fix the [parser]"}) {
		t.Errorf("by author: %q", got)
	}
	// Plain text, not a pattern: [parser] matches only itself.
	if got := subjects(proto.LogParams{Text: "[parser]"}); !slices.Equal(got, []string{"Fix the [parser]"}) {
		t.Errorf("by text: %q", got)
	}
	if got := subjects(proto.LogParams{Text: "FIX THE"}); len(got) != 2 {
		t.Errorf("any case: %q", got)
	}
}

func TestLogFilterRefuses(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	for _, p := range []proto.LogParams{
		{Author: "a\nb"},
		{Text: "a\x00"},
		{Text: "a\rb"},
		{Author: strings.Repeat("x", proto.MaxLogFilter+1)},
	} {
		_, err := Log(ctx, work, p)
		code(t, err, proto.CodeInvalid)
	}
	// An option-like value is a value: no commit has this author.
	res, err := Log(ctx, work, proto.LogParams{Author: "--all"})
	if err != nil || len(res.Commits) != 0 {
		t.Errorf("an option as a value: %+v, %v", res, err)
	}
}

func TestLogOfAFolderListsTheCommitsUnderIt(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "lib/x.txt", "x\n")
	commitAll(t, work, "add lib")
	write(t, work, "other.txt", "o\n")
	commitAll(t, work, "add other")
	write(t, work, "lib/y.txt", "y\n")
	commitAll(t, work, "add to lib")
	res, err := Log(ctx, work, proto.LogParams{Path: "lib"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Commits) != 2 || res.Commits[0].Subject != "add to lib" || res.Commits[1].Subject != "add lib" {
		t.Errorf("folder log: %+v", res.Commits)
	}
}

// The working tree against a branch lists the tracked files that differ,
// renames as renames, and not untracked files; a ref that cannot be one is
// refused before git sees it.
func TestWorktreeAgainstABranch(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	git(t, work, "branch", "old")
	write(t, work, "b.txt", "b\n")
	commitAll(t, work, "b")
	git(t, work, "mv", "a.txt", "moved.txt")
	write(t, work, "loose.txt", "untracked\n")
	res, err := WorktreeDiff(ctx, work, "old")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range res.Files {
		got[f.Path] = f.Status + f.From
	}
	if len(got) != 2 || got["b.txt"] != "A" || got["moved.txt"] != "Ra.txt" || res.Commit != git(t, work, "rev-parse", "old") {
		t.Fatalf("%+v", res)
	}
	for _, ref := range []string{"", "a\nb", strings.Repeat("x", proto.MaxRefName+1)} {
		_, err := WorktreeDiff(ctx, work, ref)
		code(t, err, proto.CodeInvalid)
	}
	_, err = WorktreeDiff(ctx, work, "--output=x")
	code(t, err, proto.CodeNotFound)
}

// The working tree is not compared in a repository whose own config names a
// clean filter, which git would run on a changed file.
func TestWorktreeDiffRunsNoCleanFilter(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	marker := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	write(t, work, ".gitattributes", "*.txt filter=x\n")
	commitAll(t, work, "filter")
	git(t, work, "config", "filter.x.clean", "echo ran >> '"+marker+"'; cat")
	write(t, work, "a.txt", "changed\n")
	_, err := WorktreeDiff(ctx, work, "HEAD")
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("the comparison ran the repository's clean filter")
	}
	if err == nil {
		t.Error("the comparison answered for a repository whose config runs a clean filter")
	}
}

// In a repository of SHA-256 objects the first commit is compared with that
// format's empty tree: its files, its diff, and a patch or diff before it.
func TestTheFirstCommitOfASHA256Repository(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	git(t, work, "init", "--object-format=sha256", "--initial-branch=main")
	setup(t, work)
	write(t, work, "a.txt", "one\n")
	git(t, work, "add", "a.txt")
	if d, err := Diff(ctx, work, "a.txt", SinceCommit); err != nil || !strings.Contains(d.Diff, "+one") {
		t.Fatalf("diff before the first commit: %+v %v", d, err)
	}
	if p, err := Patch(ctx, work, []string{"a.txt"}); err != nil || !strings.Contains(p.Diff, "+one") {
		t.Fatalf("patch before the first commit: %+v %v", p, err)
	}
	id := commitAll(t, work, "first")
	d, err := Show(ctx, work, id)
	if err != nil || len(d.Files) != 1 || d.Files[0].Status != "A" {
		t.Fatalf("show: %+v %v", d, err)
	}
	if c, err := CommitDiff(ctx, work, id, "a.txt"); err != nil || !strings.Contains(c.Diff, "+one") {
		t.Fatalf("commit diff: %+v %v", c, err)
	}
}

// Two commits are compared with each other, from's side first, and a change
// in the working tree is not among their differences.
func TestTwoCommitsAreCompared(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	older := git(t, work, "rev-parse", "HEAD")
	write(t, work, "b.txt", "b\n")
	git(t, work, "mv", "a.txt", "moved.txt")
	commitAll(t, work, "b, and a moved")
	newer := git(t, work, "rev-parse", "HEAD")
	write(t, work, "b.txt", "changed, not committed\n")
	write(t, work, "loose.txt", "untracked\n")
	res, err := CommitsDiff(ctx, work, older, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range res.Files {
		got[f.Path] = f.Status + f.From
	}
	if len(got) != 2 || got["b.txt"] != "A" || got["moved.txt"] != "Ra.txt" || res.From != older || res.Commit != newer {
		t.Fatalf("%+v", res)
	}
	// The other way round, b.txt is what the newer commit took away.
	back, err := CommitsDiff(ctx, work, newer, older)
	if err != nil || len(back.Files) != 2 || !slices.ContainsFunc(back.Files, func(f proto.CommitFile) bool { return f.Path == "b.txt" && f.Status == "D" }) {
		t.Fatalf("%+v %v", back, err)
	}
	for _, ref := range []string{"", "a\nb"} {
		_, err := CommitsDiff(ctx, work, ref, "HEAD")
		code(t, err, proto.CodeInvalid)
	}
	_, err = CommitsDiff(ctx, work, "HEAD", "no-such-branch")
	code(t, err, proto.CodeNotFound)
}

// vcs.worktreeDiff with a From compares the two commits, for a Watch device
// too; without one it is the working tree's comparison it always was.
func TestAWatchDeviceComparesTwoCommits(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	older := git(t, work, "rev-parse", "HEAD")
	write(t, work, "b.txt", "b\n")
	commitAll(t, work, "b")
	write(t, work, "a.txt", "changed, not committed\n")
	srv := api.New(api.Options{})
	Register(srv, func(proto.CheckoutParams) (string, error) { return work, nil }, &gitHistory{before: map[string]string{}}, nil, nil)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	var two, tree proto.WorktreeDiff
	if e := c.Call("vcs.worktreeDiff", proto.WorktreeDiffParams{Ref: "HEAD", From: older}, &two); e != nil {
		t.Fatal(e)
	}
	if len(two.Files) != 1 || two.Files[0].Path != "b.txt" || two.From != older {
		t.Errorf("two commits: %+v", two)
	}
	if e := c.Call("vcs.worktreeDiff", proto.WorktreeDiffParams{Ref: "HEAD"}, &tree); e != nil {
		t.Fatal(e)
	}
	if len(tree.Files) != 1 || tree.Files[0].Path != "a.txt" || tree.From != "" {
		t.Errorf("the working tree: %+v", tree)
	}
}
