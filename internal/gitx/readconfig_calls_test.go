package gitx

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Whether a git command compares the working tree with the index, and so runs a clean
// filter, is decided where it is called (see UnsafeReadConfig). A call added without that
// decision would start reading checkouts ungated, so this lists how often each file names
// such a command and fails when a count changes: gate the new call (or decide that it
// needs none, as for a tree-only diff or a worktree add), then update the number.
// ls-files counts because -m or --modified through it compares the working tree.
// Counts are of the quoted words in the non-test files of gitx.
func TestEveryCallThatComparesTheWorkingTreeIsAccountedFor(t *testing.T) {
	t.Parallel()
	words := []string{"status", "diff", "add", "update-index", "stash", "diff-files", "diff-index", "ls-files", "--modified"}
	want := map[string]map[string]int{
		// ApplyThreeWay reads and merges the working tree: its caller checks
		// UnsafeWriteConfig first, as for any command that writes files.
		"apply.go":   {"update-index": 2, "ls-files": 3},
		"changes.go": {"status": 1, "diff": 1, "diff-index": 1, "ls-files": 1},
		// Names, not calls: the commands writingIndex runs again for a held index.
		"commit.go":        {"add": 1, "update-index": 1},
		"grep.go":          {"status": 1, "ls-files": 1}, // WorkingChanges checks UnsafeReadConfig first; the ls-files lists names
		"ide.go":           {"update-index": 1},          // RefreshIndex checks UnsafeReadConfig first
		"keepwork.go":      {"add": 1},                   // KeepWork checks UnsafeReadConfig first
		"snapshot.go":      {"diff": 1},
		"snapshotadd.go":   {"status": 1, "add": 2, "update-index": 1, "diff-index": 1, "ls-files": 2},
		"snapshotindex.go": {"ls-files": 1},
		"status.go":        {"status": 2, "ls-files": 1},
		"worktree.go":      {"add": 1},
	}
	for _, dir := range []string{"."} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		sort.Strings(files)
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			key := filepath.ToSlash(f)
			key = strings.TrimPrefix(key, "./")
			for _, w := range words {
				if n := strings.Count(string(b), `"`+w+`"`); n != want[key][w] {
					t.Errorf("%s names %q %d times, the list says %d: gate the new call with UnsafeReadConfig, or decide it needs none, then update the list", key, w, n, want[key][w])
				}
			}
		}
	}
}
