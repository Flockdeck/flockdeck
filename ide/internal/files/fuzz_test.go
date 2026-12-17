package files

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// fuzzed is every method Register adds.
var fuzzed = []string{
	"files.browse", "files.tree", "files.names", "files.read", "files.download",
	"files.write", "files.upload", "files.find", "files.search",
	"files.replacePreview", "files.replace", "files.watch", "files.create",
	"files.rename", "files.compareFolders", "files.copy", "files.delete",
}

// FuzzMethods sends each files method params from a broken or hostile
// client, in the checkout's project so that they reach past the lookup. An
// answer may refuse them, but never as an internal error, which a panic or an
// unhandled case gives. Nothing outside the project changes: not a file beside
// it, and no new one there.
func FuzzMethods(f *testing.F) {
	for i := range fuzzed {
		f.Add(uint8(i), []byte(`{"path":"a.txt","content":"x","to":"b.txt","query":"x","paths":["a.txt"]}`))
		f.Add(uint8(i), []byte(`{"path":"../../x","from":"sub/../..","to":"/","folder":"C:\\"}`))
		f.Add(uint8(i), []byte(`{"path":"../outside.txt","content":"x","to":"../outside.txt","paths":["../outside.txt"]}`))
	}
	f.Fuzz(func(t *testing.T, method uint8, params []byte) {
		var p map[string]any
		if json.Unmarshal(params, &p) != nil {
			return
		}
		beside := t.TempDir()
		root := filepath.Join(beside, "project")
		if err := os.MkdirAll(filepath.Join(root, "sub"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(beside, "outside.txt"), []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		srv, checkout := served(t, root, nil)
		p["projectId"] = checkout.ProjectID
		c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
		name := fuzzed[int(method)%len(fuzzed)]
		if e := c.Call(name, p, nil); e != nil && e.Code == proto.CodeInternal {
			t.Fatalf("%s %s: %+v", name, params, e)
		}
		entries, _ := os.ReadDir(beside)
		kept, _ := os.ReadFile(filepath.Join(beside, "outside.txt"))
		if len(entries) != 2 || string(kept) != "keep" {
			t.Fatalf("%s %s changed what is beside the project: %d entries, outside.txt %q", name, params, len(entries), kept)
		}
	})
}
