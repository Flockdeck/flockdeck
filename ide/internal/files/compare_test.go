package files

import (
	"reflect"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestCompareFoldersListsWhatDiffers(t *testing.T) {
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
