package diskfile

import (
	"os"
	"path/filepath"
	"testing"
)

// The attributes and tags of the files a cloud provider keeps, as Windows
// reports them. Placeholders cannot be made without a provider, so the
// classification is tested on the values.
func TestCloudFilesAreToldApart(t *testing.T) {
	for _, c := range []struct {
		name        string
		attrs, tag  uint32
		cloud, away bool
	}{
		{"a plain file", 0x20, 0, false, false},
		{"OneDrive, kept on this computer", 0x20 | attrReparsePoint, 0x9000601A, true, false},
		{"OneDrive, online only", 0x20 | attrReparsePoint | attrRecallOnDataAccess, 0x9000601A, true, true},
		{"IO_REPARSE_TAG_CLOUD itself", attrReparsePoint, tagCloud, true, false},
		{"IO_REPARSE_TAG_CLOUD_F", attrReparsePoint, 0x9000F01A, true, false},
		{"a folder to be fetched when opened", 0x10 | attrReparsePoint | attrRecallOnOpen, 0x9000101A, true, true},
		{"an offline file on a network share", 0x20 | attrOffline, 0, false, true},
		{"a symbolic link", attrReparsePoint, 0xA000000C, false, false},
		{"a junction", 0x10 | attrReparsePoint, 0xA0000003, false, false},
		{"another tag with the cloud bits", attrReparsePoint, 0x9000001B, false, false},
		{"a cloud tag without the reparse attribute", 0x20, 0x9000601A, false, false},
	} {
		if got := classify(c.attrs, c.tag); got.cloud != c.cloud || got.onlineOnly != c.away {
			t.Errorf("%s: %+v, want cloud %v, online only %v", c.name, got, c.cloud, c.away)
		}
	}
}

// A file on disk is regular and kept here; a folder is neither.
func TestAPlainFileIsRegularAndKeptHere(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	if !Regular(fi, p) || OnlineOnly(fi) {
		t.Errorf("a.txt: regular %v, online only %v", Regular(fi, p), OnlineOnly(fi))
	}
	di, _ := os.Lstat(dir)
	if Regular(di, dir) {
		t.Error("a folder is regular")
	}
}
