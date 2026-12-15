package vcs

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// awkwardNames are file names that break code which passes paths to git as
// pathspecs or options, reads them back without -z, or compares them by
// bytes: spaces, quotes, # and %, leading dashes, glob characters, names
// outside ASCII, composed (NFC) and decomposed (NFD) as macOS stores them,
// and a path longer than Windows allows by default. A name with a backslash
// is refused (TestABackslashNameIsRefusedPlainly).
func awkwardNames() []string {
	names := []string{
		"with space.txt", "it's.txt", "#hash %20.txt", "100%.txt", "-dash.txt", "--dashes.txt",
		"a[1].txt", "semi;colon $dollar !bang {brace}.txt", "back`tick.txt",
		"café.txt", "café decomposed.txt", "日本語.txt",
		"dir with space/inner -file.txt", "(top)x.txt",
		// Over Windows' 260 characters once in a temporary folder.
		strings.Repeat("d", 80) + "/" + strings.Repeat("e", 80) + "/" + strings.Repeat("f", 80) + "/long name.txt",
	}
	if runtime.GOOS != "windows" {
		names = append(names, `quo"te.txt`, "tab\there.txt", "new\nline.txt", "star*.txt", "q?.txt", ":(top)magic.txt")
	}
	return names
}

// listedAs is name as git lists it, and so as a client sends it back: git on
// macOS composes names (core.precomposeunicode), whatever the disk holds.
func listedAs(name string) string {
	if runtime.GOOS == "darwin" {
		return norm.NFC.String(name)
	}
	return name
}

// changedLine is the line a file named name holds once changed, with the name
// on one line, as a name may hold a line break.
func changedLine(name string) string { return "changed " + strconv.Quote(name) }

// awkwardRepo is a checkout where names were committed holding "one", and
// then changed. Through Commit: a plain git add skips a long path on Windows.
func awkwardRepo(t *testing.T, names ...string) string {
	t.Helper()
	work, _ := repos(t)
	listed := make([]string, len(names))
	for i, n := range names {
		write(t, work, n, "one\n")
		listed[i] = listedAs(n)
	}
	if _, err := Commit(ctx, work, listed, "awkward names", ""); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		write(t, work, n, "one\n"+changedLine(n)+"\n")
	}
	return work
}

// Status lists every changed file with an awkward name under its own name.
func TestAwkwardNamesAreListed(t *testing.T) {
	t.Parallel()
	names := awkwardNames()
	work := awkwardRepo(t, names...)
	var listed []string
	for _, c := range status(t, work).Changes {
		listed = append(listed, c.Path)
	}
	for _, n := range names {
		if !slices.Contains(listed, listedAs(n)) {
			t.Errorf("status lists %q, not %q", listed, listedAs(n))
		}
	}
}

// Every file with an awkward name is diffed, staged, unstaged, committed,
// read at a commit, blamed, reverted and deleted under its own name: never
// "file not found", and never another file. Each name has a checkout of its
// own, so that one touching another would show.
func TestAwkwardNamesWorkEverywhere(t *testing.T) {
	t.Parallel()
	for _, n := range awkwardNames() {
		t.Run(n, func(t *testing.T) {
			t.Parallel()
			work, p := awkwardRepo(t, n), listedAs(n)
			if d, err := Diff(ctx, work, p, SinceCommit); err != nil || !strings.Contains(d.Diff, "+"+changedLine(n)) {
				t.Fatalf("diff: %v %q", err, d.Diff)
			}
			if err := Stage(ctx, work, []string{p}); err != nil {
				t.Fatalf("stage: %v", err)
			}
			if d, err := Diff(ctx, work, p, Staged); err != nil || !strings.Contains(d.Diff, "+"+changedLine(n)) {
				t.Fatalf("staged diff: %v %q", err, d.Diff)
			}
			if err := Unstage(ctx, work, []string{p}); err != nil {
				t.Fatalf("unstage: %v", err)
			}
			if d, err := Diff(ctx, work, p, Staged); err != nil || d.Diff != "" {
				t.Fatalf("staged diff after unstaging: %v %q", err, d.Diff)
			}
			if _, data, err := FileAt(ctx, work, p, "HEAD"); err != nil || string(data) != "one\n" {
				t.Fatalf("at HEAD: %v %q", err, data)
			}
			if b, err := Blame(ctx, work, p); err != nil || len(b.Ranges) == 0 {
				t.Fatalf("blame: %v %+v", err, b)
			}
			if err := Revert(ctx, work, []string{p}); err != nil {
				t.Fatalf("revert: %v", err)
			}
			if got := read(t, work, n); got != "one\n" {
				t.Fatalf("after revert %q", got)
			}
			write(t, work, n, "two\n")
			res, err := Commit(ctx, work, []string{p}, "commit "+n, "")
			if err != nil {
				t.Fatalf("commit: %v", err)
			}
			if d, err := CommitDiff(ctx, work, res.Commit, p); err != nil || !strings.Contains(d.Diff, "+two") {
				t.Fatalf("commit diff: %v %q", err, d.Diff)
			}
			if err := os.Remove(filepath.Join(work, filepath.FromSlash(n))); err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(status(t, work).Changes, func(c proto.Change) bool { return c.Path == p }) {
				t.Fatal("a deleted file is not listed")
			}
			if err := Revert(ctx, work, []string{p}); err != nil {
				t.Fatalf("revert of a deletion: %v", err)
			}
			if got := read(t, work, n); got != "two\n" {
				t.Fatalf("after reverting the deletion %q", got)
			}
			if left := status(t, work).Changes; len(left) != 0 {
				t.Fatalf("left changed: %+v", left)
			}
		})
	}
}

// A name that reads as pathspec magic, such as ":(top)magic.txt", is looked
// up as that name. Made with git's plumbing, as Windows cannot hold the name
// in a folder, so the lookup runs on every system.
func TestANameThatReadsAsMagicIsLookedUpAsItself(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "content", "magic\n")
	blob := strings.TrimSpace(gittest.Run(t, work, "hash-object", "-w", "content"))
	gittest.Run(t, work, "-c", "core.protectNTFS=false", "update-index", "--add", "--cacheinfo", "100644,"+blob+",:(top)magic.txt")
	gittest.Run(t, work, "-c", "core.protectNTFS=false", "commit", "-q", "-m", "magic")
	id := strings.TrimSpace(gittest.Run(t, work, "rev-parse", "HEAD"))
	got, _, err := blobAt(ctx, work, id, ":(top)magic.txt", false)
	if err != nil || got != blob {
		t.Fatalf("blobAt = %q, %v; want %s", got, err, blob)
	}
}

// A name with a backslash, which Linux and macOS allow, is refused with why,
// before git is asked: Windows would read it as two names.
func TestABackslashNameIsRefusedPlainly(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	err := Stage(ctx, work, []string{`back\slash.txt`})
	if err == nil || !strings.Contains(err.Error(), "name has a backslash in it: back\\slash.txt") {
		t.Fatalf("Stage = %v", err)
	}
}
