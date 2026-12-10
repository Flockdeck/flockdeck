package history

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// The methods over a connection: a watching device lists and reads versions
// as files.read would let it, and only the owner restores.
func TestTheMethodsAndWhoMayUseThem(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	f.src.Put(root, "src/a.go", []byte("first"))
	f.Record(root, "src/a.go", you)
	f.src.Put(root, "src/a.go", []byte("second"))
	f.Record(root, "src/a.go", session)
	srv := api.New(api.Options{})
	Register(srv, f.Book, func(proto.CheckoutParams) (string, error) { return root, nil })
	owner := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	watch := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	file := proto.PathParams{Path: "src/a.go"}

	var list proto.HistoryList
	if e := watch.Call("history.list", file, &list); e != nil {
		t.Fatal(e)
	}
	if len(list.Entries) != 2 || list.Entries[0].By != session || list.Entries[1].By != you || list.Entries[0].At == "" {
		t.Fatalf("list %+v", list)
	}
	first := proto.HistoryParams{Path: "src/a.go", ID: list.Entries[1].ID}
	var read proto.ReadResult
	if e := watch.Call("history.read", first, &read); e != nil || read.Size != 5 || read.Version != f.src.Version([]byte("first")) {
		t.Fatalf("read %+v %v", read, e)
	}
	var folder proto.HistoryFolder
	if e := watch.Call("history.folder", proto.PathParams{Path: "src"}, &folder); e != nil || len(folder.Files) != 1 || folder.Files[0].Count != 2 || !folder.Files[0].Exists {
		t.Fatalf("folder %+v %v", folder, e)
	}

	if e := watch.Call("history.restore", first, nil); e == nil || e.Code != proto.CodeForbidden {
		t.Fatalf("a watching device restored: %v", e)
	}
	if e := watch.Call("history.list", proto.PathParams{Path: ".git/config"}, nil); e == nil || e.Code != proto.CodeForbidden {
		t.Errorf("a watching device listed inside .git: %v", e)
	}
	// History takes the same paths files.read does, so a backslash or a NUL
	// is refused here too.
	for _, p := range []string{"../x", `src\a.go`, "src/a.go\x00"} {
		if e := owner.Call("history.list", proto.PathParams{Path: p}, nil); e == nil || e.Code != proto.CodeInvalid {
			t.Errorf("history.list %q: %v", p, e)
		}
	}
	if e := owner.Call("history.restore", first, nil); e != nil || string(f.src.Get(root, "src/a.go")) != "first" {
		t.Fatalf("restore: %v, file holds %q", e, f.src.Get(root, "src/a.go"))
	}
	if e := owner.Call("history.read", proto.HistoryParams{Path: "src/a.go", ID: "999"}, nil); e == nil || e.Code != proto.CodeNotFound {
		t.Errorf("an unknown version: %v", e)
	}
}
