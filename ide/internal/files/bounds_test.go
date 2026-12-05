package files

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

type memory struct {
	in, out chan []byte
	ctx     context.Context
}

func (m memory) Read(context.Context) ([]byte, error) {
	select {
	case b := <-m.in:
		return b, nil
	case <-m.ctx.Done():
		return nil, io.EOF
	}
}

func (m memory) Write(_ context.Context, b []byte) error {
	select {
	case m.out <- b:
		return nil
	case <-m.ctx.Done():
		return io.EOF
	}
}

func (m memory) Close() error { return nil }

// dial serves a connection in memory and returns a call on it. Streams are
// never given credit.
func dial(t *testing.T, srv *api.Server, role proto.Role) func(method string, params any) proto.Response {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	m := memory{in: make(chan []byte), out: make(chan []byte, 4096), ctx: ctx}
	served := make(chan struct{})
	go func() { defer close(served); _ = srv.ServeConn(ctx, m, role) }()
	t.Cleanup(func() { cancel(); <-served })
	responses := make(chan proto.Response, 4096)
	go func() {
		for {
			select {
			case b := <-m.out:
				var r proto.Response
				f, err := proto.Decode(b)
				if err == nil && f.Type == proto.FrameControl && json.Unmarshal(f.Payload, &r) == nil && r.ID != 0 {
					responses <- r
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	var id uint64
	call := func(method string, params any) proto.Response {
		t.Helper()
		id++
		raw, _ := json.Marshal(params)
		b, _ := json.Marshal(proto.Request{ID: id, Method: method, Params: raw})
		msg, err := proto.Frame{Type: proto.FrameControl, Payload: b}.Encode()
		if err != nil {
			t.Fatal(err)
		}
		m.in <- msg
		select {
		case r := <-responses:
			return r
		case <-time.After(10 * time.Second):
			t.Fatal("no answer to " + method)
			return proto.Response{}
		}
	}
	if r := call("hello", proto.HelloParams{Major: proto.Major}); r.Error != nil {
		t.Fatal(r.Error)
	}
	return call
}

func served(t *testing.T, root string) (*api.Server, proto.CheckoutParams) {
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
	Register(srv, projects)
	return srv, proto.CheckoutParams{ProjectID: project.ID}
}

func TestHeldFilesAreBoundedAndWatchLeavesTheOwnerRoom(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "big"), make([]byte, proto.MaxFileSize), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, checkout := served(t, root)
	read := proto.PathParams{CheckoutParams: checkout, Path: "big"}
	fill := func(role proto.Role) (n int) {
		call := dial(t, srv, role)
		for range 128 {
			if r := call("files.read", read); r.Error != nil {
				if r.Error.Code != proto.CodeUnavailable {
					t.Fatal(r.Error)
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
	srv, checkout := served(t, root)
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
			if r := watch(method, at(p)); r.Error == nil || r.Error.Code != proto.CodeForbidden {
				t.Errorf("watch %s %s: %v", method, p, r.Error)
			}
			if r := owner(method, at(p)); r.Error != nil {
				t.Errorf("owner %s %s: %v", method, p, r.Error)
			}
		}
	}
	if r := watch("files.read", at("a.txt")); r.Error != nil {
		t.Error(r.Error)
	}
	// A checkout that is itself inside .git.
	inside, gitCheckout := served(t, filepath.Join(root, ".git"))
	w := dial(t, inside, proto.RoleWatch)
	if r := w("files.read", proto.PathParams{CheckoutParams: gitCheckout, Path: "config"}); r.Error == nil {
		t.Error("watch read a file of a project rooted in .git")
	}
	if r := w("files.names", gitCheckout); r.Error == nil {
		t.Error("watch listed a project rooted in .git")
	}
	if r := w("files.search", proto.SearchParams{CheckoutParams: gitCheckout, Query: "needle"}); r.Error == nil {
		t.Error("watch searched a project rooted in .git")
	}
}
