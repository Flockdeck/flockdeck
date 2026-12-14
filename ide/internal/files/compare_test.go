package files

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestCompareFoldersListsWhatDiffers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for p, text := range map[string]string{
		"a/same.txt": "x", "b/same.txt": "x",
		"a/longer.txt": "x", "b/longer.txt": "xy",
		"a/bytes.txt": "ab", "b/bytes.txt": "ba",
		"a/gone/old.txt": "o",
		"b/new.txt":      "n",
		"b/.git/config":  "[core]",
	} {
		put(t, dir, p, text)
	}
	got, err := CompareFolders(dir, "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	want := []proto.FolderEntry{
		{Path: "bytes.txt", State: proto.FolderChanged},
		{Path: "gone/old.txt", State: proto.FolderRemoved},
		{Path: "longer.txt", State: proto.FolderChanged},
		{Path: "new.txt", State: proto.FolderAdded},
	}
	if !reflect.DeepEqual(got.Entries, want) {
		t.Errorf("entries: %+v, want %+v", got.Entries, want)
	}
}

// Past the read limit, files of one size are listed as unchecked, not read.
func TestCompareFoldersStopsReadingAtItsLimit(t *testing.T) {
	was := compareRead
	compareRead = 3
	t.Cleanup(func() { compareRead = was })
	dir := t.TempDir()
	put(t, dir, "a/f.txt", "ab")
	put(t, dir, "b/f.txt", "ab")
	got, err := CompareFolders(dir, "a", "b")
	if err != nil || len(got.Entries) != 1 || got.Entries[0].State != proto.FolderUnchecked {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestCompareFoldersRefuses(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "a/f.txt", "a")
	put(t, dir, ".git/x/f.txt", "a")
	for _, c := range []struct {
		left, right string
		code        proto.Code
	}{
		{"a", "a/f.txt", proto.CodeInvalid},
		{"a", ".git/x", proto.CodeInvalid},
		{"a", "../out", proto.CodeInvalid},
		{"a", "missing", proto.CodeNotFound},
	} {
		_, err := CompareFolders(dir, c.left, c.right)
		wantCode(t, err, c.code)
	}
}

// A link on the way to a folder is followed only where a copy's would be:
// never into git's own folder.
func TestCompareFoldersRefusesALinkThroughGit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "a/f.txt", "a")
	put(t, dir, ".git/objects/f.txt", "a")
	if err := os.Symlink(".git", filepath.Join(dir, "l")); err != nil {
		t.Skip("links cannot be made here:", err)
	}
	_, err := CompareFolders(dir, "l/objects", "a")
	wantCode(t, err, proto.CodeInvalid)
}

func TestCompareFoldersListsAtMostWhatFitsOneAnswer(t *testing.T) {
	t.Parallel()
	var entries []proto.FolderEntry
	for i := range proto.MaxFolderDiffEntries + 1 {
		entries = append(entries, proto.FolderEntry{Path: strconv.Itoa(i), State: proto.FolderAdded})
	}
	if got, cut := capEntries(entries); len(got) != proto.MaxFolderDiffEntries || !cut {
		t.Errorf("by count: %d, %v", len(got), cut)
	}
	// A control byte is sent as six, so this path is longer sent than the cap.
	long := []proto.FolderEntry{{Path: strings.Repeat("\x01", maxFolderDiffBytes/5)}, {Path: "y"}}
	if got, cut := capEntries(long); len(got) != 0 || !cut {
		t.Errorf("by size: %d, %v", len(got), cut)
	}
	if got, cut := capEntries(entries[:3]); len(got) != 3 || cut {
		t.Errorf("a few: %d, %v", len(got), cut)
	}
}
