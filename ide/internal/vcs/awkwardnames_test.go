package vcs

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// awkwardNames are file names that break code which passes paths to git as
// pathspecs or options, reads them back without -z, or compares them by
// bytes: spaces, quotes, # and %, leading dashes, glob characters, names
// outside ASCII, composed (NFC) and decomposed (NFD) as macOS stores them,
// and a path longer than Windows allows by default.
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
		names = append(names, `quo"te.txt`, "tab\there.txt", "new\nline.txt", `back\slash.txt`, "star*.txt", "q?.txt", ":(top)magic.txt")
	}
	return names
}

// Every file with an awkward name is listed, diffed, staged, unstaged,
// committed, read at a commit, blamed, reverted and deleted under its own
// name: never "file not found", and never another file.
func TestAwkwardNamesWorkEverywhere(t *testing.T) {
	work, _ := repos(t)
	names := awkwardNames()
	for _, n := range names {
		write(t, work, n, "one\n")
	}
	// Through Commit: a plain git add skips a long path on Windows.
	if _, err := Commit(ctx, work, names, "awkward names", ""); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		write(t, work, n, "one\nchanged "+n+"\n")
	}
	st := status(t, work)
	var listed []string
	for _, c := range st.Changes {
		listed = append(listed, c.Path)
	}
	for _, n := range names {
		if !slices.Contains(listed, n) {
			t.Errorf("status lists %q, not %q", listed, n)
		}
	}
	for _, n := range names {
		t.Run(n, func(t *testing.T) {
			if d, err := Diff(ctx, work, n, SinceCommit); err != nil || !strings.Contains(d.Diff, "+changed "+n) {
				t.Fatalf("diff: %v %q", err, d.Diff)
			}
			if err := Stage(ctx, work, []string{n}); err != nil {
				t.Fatalf("stage: %v", err)
			}
			if d, err := Diff(ctx, work, n, Staged); err != nil || !strings.Contains(d.Diff, "+changed "+n) {
				t.Fatalf("staged diff: %v %q", err, d.Diff)
			}
			if err := Unstage(ctx, work, []string{n}); err != nil {
				t.Fatalf("unstage: %v", err)
			}
			if d, err := Diff(ctx, work, n, Staged); err != nil || d.Diff != "" {
				t.Fatalf("staged diff after unstaging: %v %q", err, d.Diff)
			}
			if _, data, err := FileAt(ctx, work, n, "HEAD"); err != nil || string(data) != "one\n" {
				t.Fatalf("at HEAD: %v %q", err, data)
			}
			if b, err := Blame(ctx, work, n); err != nil || len(b.Ranges) == 0 {
				t.Fatalf("blame: %v %+v", err, b)
			}
			if err := Revert(ctx, work, []string{n}); err != nil {
				t.Fatalf("revert: %v", err)
			}
			if got := read(t, work, n); got != "one\n" {
				t.Fatalf("after revert %q", got)
			}
			write(t, work, n, "two\n")
			res, err := Commit(ctx, work, []string{n}, "commit "+n, "")
			if err != nil {
				t.Fatalf("commit: %v", err)
			}
			if d, err := CommitDiff(ctx, work, res.Commit, n); err != nil || !strings.Contains(d.Diff, "+two") {
				t.Fatalf("commit diff: %v %q", err, d.Diff)
			}
			if err := os.Remove(filepath.Join(work, filepath.FromSlash(n))); err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(status(t, work).Changes, func(c proto.Change) bool { return c.Path == n }) {
				t.Fatal("a deleted file is not listed")
			}
			if err := Revert(ctx, work, []string{n}); err != nil {
				t.Fatalf("revert of a deletion: %v", err)
			}
			if got := read(t, work, n); got != "two\n" {
				t.Fatalf("after reverting the deletion %q", got)
			}
		})
	}
	// Only the files changed on purpose were touched.
	for _, c := range status(t, work).Changes {
		if !slices.Contains(names, c.Path) {
			t.Errorf("%q changed", c.Path)
		}
	}
}
