package files

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Browsing lists the folders of a folder, home with none named, and leaves
// out files and the state directory, which it also refuses to enter.
func TestBrowseListsFoldersAndNotTheStateDirectory(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, "config", "flockdeck-ide")
	for _, d := range []string{filepath.Join(root, "code"), filepath.Join(root, "Apps"), filepath.Join(root, "config", "other"), state} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	linkDir(t, state, filepath.Join(root, "linked"))
	Protect(state)
	defer Protect(filepath.Join(root, "nothing"))

	got, err := Browse(root)
	if err != nil || got.Path != root || got.Parent != filepath.Dir(root) || !slices.Equal(got.Folders, []string{"Apps", "code", "config"}) {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := Browse(filepath.Join(root, "config")); err != nil || !slices.Equal(got.Folders, []string{"other"}) {
		t.Fatalf("the state directory was listed: %+v %v", got, err)
	}
	for _, p := range []string{state, filepath.Join(root, "linked")} {
		if _, err := Browse(p); err != errProtected {
			t.Errorf("browsed %s: %v", p, err)
		}
	}
	if _, err := Browse(filepath.Join(root, "notes.txt")); err == nil {
		t.Error("browsed a file")
	}
	if _, err := Browse(filepath.Join(root, "gone")); err == nil || err.(*proto.Error).Code != proto.CodeNotFound {
		t.Error("a missing folder:", err)
	}
	if _, err := Browse("code"); err == nil || err.(*proto.Error).Code != proto.CodeInvalid {
		t.Error("a relative path:", err)
	}
	home := "HOME"
	if runtime.GOOS == "windows" {
		home = "USERPROFILE"
	}
	t.Setenv(home, root)
	if got, err := Browse(""); err != nil || got.Path != root {
		t.Fatalf("home: %+v %v", got, err)
	}
	if got, err := Browse(filepath.Join(root, "code")); err != nil || got.Folders == nil {
		t.Fatalf("an empty folder lists none, not null: %+v %v", got, err)
	}
}

// Choosing a folder to open is the Owner's, as opening it is.
func TestAWatchDeviceCannotBrowse(t *testing.T) {
	t.Parallel()
	srv, _ := served(t, t.TempDir(), nil)
	watch := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	if e := watch.Call("files.browse", proto.BrowseParams{}, nil); e == nil || e.Code != proto.CodeForbidden {
		t.Fatal("a watch device browsed:", e)
	}
	owner := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	var got proto.BrowseResult
	if e := owner.Call("files.browse", proto.BrowseParams{Path: t.TempDir()}, &got); e != nil || got.Folders == nil {
		t.Fatal(e)
	}
}
