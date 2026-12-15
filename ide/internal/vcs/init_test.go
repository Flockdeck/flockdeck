package vcs

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestInitMakesAFolderARepositoryWithItsFilesAsChanges(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Status(ctx, "p", dir); err == nil {
		t.Fatal("a folder in no repository has a status")
	}
	if err := Init(ctx, dir); err != nil {
		t.Fatal(err)
	}
	st, err := Status(ctx, "p", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Changes) != 1 || st.Changes[0].Path != "a.txt" {
		t.Fatalf("changes = %+v, want a.txt", st.Changes)
	}
	// A second time, the folder is a repository already.
	code(t, Init(ctx, dir), proto.CodeConflict)
}
