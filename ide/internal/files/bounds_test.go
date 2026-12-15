package files

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// dial serves a connection in memory and returns a call on it. Streams are
// never given credit.
func dial(t *testing.T, srv *api.Server, role proto.Role) func(method string, params any) *proto.Error {
	t.Helper()
	c := apitest.Connect(t, srv, context.Background(), role)
	return func(method string, params any) *proto.Error { return c.Call(method, params, nil) }
}

// served serves the checkout root; h, which may be nil, is its local history.
func served(t *testing.T, root string, h History) (*api.Server, proto.CheckoutParams) {
	t.Helper()
	projects, err := OpenProjects(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project, err := projects.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	srv := api.New(api.Options{})
	Register(srv, projects, h)
	return srv, proto.CheckoutParams{ProjectID: project.ID}
}

func TestHeldFilesAreBoundedAndWatchLeavesTheOwnerRoom(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "big"), make([]byte, proto.MaxFileSize), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, checkout := served(t, root, nil)
	read := proto.PathParams{CheckoutParams: checkout, Path: "big"}
	fill := func(role proto.Role) (n int) {
		call := dial(t, srv, role)
		for range 128 {
			if e := call("files.read", read); e != nil {
				if e.Code != proto.CodeUnavailable {
					t.Fatal(e)
				}
				break
			}
			n++
		}
		return n
	}
	total := 0
	for i := range 4 {
		n := fill(proto.RoleWatch)
		if n > 20 {
			t.Fatalf("watch connection %d holds %d files of 5 MiB", i, n)
		}
		total += n
	}
	if total > 40 {
		t.Fatalf("watch connections hold %d files of 5 MiB", total)
	}
	if n := fill(proto.RoleOwner); n < 10 {
		t.Fatalf("the owner could open only %d files", n)
	}
}

func TestWatchReadsNothingInsideGit(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, p := range []string{".git/config", "sub/.git/config", "a.txt"} {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("needle"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := os.Symlink(".git", filepath.Join(root, "inner")) == nil
	srv, checkout := served(t, root, nil)
	at := func(p string) proto.PathParams { return proto.PathParams{CheckoutParams: checkout, Path: p} }
	watch, owner := dial(t, srv, proto.RoleWatch), dial(t, srv, proto.RoleOwner)
	reads := []string{".git/config", ".GIT/config", "sub/.git/config"}
	trees := []string{".git", "sub/.git"}
	if link {
		reads, trees = append(reads, "inner/config"), append(trees, "inner")
	}
	for method, paths := range map[string][]string{"files.read": reads, "files.tree": trees} {
		for _, p := range paths {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); err != nil {
				continue // a file system that tells case apart
			}
			if e := watch(method, at(p)); e == nil || e.Code != proto.CodeForbidden {
				t.Errorf("watch %s %s: %v", method, p, e)
			}
			if e := owner(method, at(p)); e != nil {
				t.Errorf("owner %s %s: %v", method, p, e)
			}
		}
	}
	if e := watch("files.read", at("a.txt")); e != nil {
		t.Error(e)
	}
	// A checkout that is itself inside .git.
	inside, gitCheckout := served(t, filepath.Join(root, ".git"), nil)
	w := dial(t, inside, proto.RoleWatch)
	if w("files.read", proto.PathParams{CheckoutParams: gitCheckout, Path: "config"}) == nil {
		t.Error("watch read a file of a project rooted in .git")
	}
	if w("files.names", gitCheckout) == nil {
		t.Error("watch listed a project rooted in .git")
	}
	if w("files.find", proto.FindParams{CheckoutParams: gitCheckout, Query: "a"}) == nil {
		t.Error("watch found files of a project rooted in .git")
	}
	if w("files.search", proto.SearchParams{CheckoutParams: gitCheckout, Query: "needle"}) == nil {
		t.Error("watch searched a project rooted in .git")
	}
}

// A file that grew past what the connection may hold between its size being
// read and its contents is refused as too much, not as a crash, and holds
// nothing afterwards.
func TestAFileThatGrewTooMuchIsRefusedPlainly(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("small\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	grow := true
	readFile = func(dir, p string) ([]byte, string, error) {
		if grow {
			// Past the 96 MB a connection may hold; the pages are never touched.
			return make([]byte, 100<<20), "", nil
		}
		return Read(dir, p)
	}
	defer func() { readFile = Read }()
	srv, checkout := served(t, root, nil)
	call := dial(t, srv, proto.RoleOwner)
	read := proto.PathParams{CheckoutParams: checkout, Path: "a.txt"}
	if e := call("files.read", read); e == nil || e.Code != proto.CodeUnavailable {
		t.Fatalf("got %+v, want unavailable", e)
	}
	grow = false
	if e := call("files.read", read); e != nil {
		t.Fatalf("the next read was refused: %+v", e)
	}
}

// A file read again with the version the client holds, as a reconnect reads
// every open file, opens no stream: the bytes are not sent twice.
func TestAFileTheClientHoldsIsNotSentAgain(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, checkout := served(t, root, nil)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	read := func(have string) proto.ReadResult {
		t.Helper()
		var r proto.ReadResult
		if e := c.Call("files.read", proto.ReadParams{PathParams: proto.PathParams{CheckoutParams: checkout, Path: "a.txt"}, Have: have}, &r); e != nil {
			t.Fatal(e)
		}
		return r
	}
	first := read("")
	if first.Same || first.Stream == 0 || first.Version != Version([]byte("hello")) {
		t.Fatalf("first read %+v", first)
	}
	if again := read(first.Version); !again.Same || again.Stream != 0 || again.Version != first.Version || again.Size != 5 {
		t.Errorf("read with its version: %+v", again)
	}
	if other := read("stale"); other.Same || other.Stream == 0 {
		t.Errorf("read with another version: %+v", other)
	}
}
