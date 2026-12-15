package files

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Scratch files live in the state directory, which is otherwise refused, and
// are made, read, renamed and deleted with the files methods.
func TestScratchFilesAreAFolderOfTheirOwn(t *testing.T) {
	state := t.TempDir()
	Protect(state)
	t.Cleanup(func() { Protect(filepath.Join(t.TempDir(), "none")) })
	projects, err := OpenProjects(state)
	if err != nil {
		t.Fatal(err)
	}
	project, err := projects.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := api.New(api.Options{})
	Register(srv, projects, nil)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	scratch := proto.CheckoutParams{ProjectID: project.ID, Checkout: proto.ScratchCheckout}
	at := func(path string) proto.PathParams { return proto.PathParams{CheckoutParams: scratch, Path: path} }

	if e := c.Call("files.create", proto.CreateParams{PathParams: at("notes.md"), Kind: proto.KindFile, Content: "# Notes\n"}, &proto.Empty{}); e != nil {
		t.Fatal(e)
	}
	dir := filepath.Join(state, "scratch", project.ID)
	if b, err := os.ReadFile(filepath.Join(dir, "notes.md")); err != nil || string(b) != "# Notes\n" {
		t.Fatalf("on disk %q %v", b, err)
	}
	if e := c.Call("files.rename", proto.MoveParams{PathParams: at("notes.md"), To: "todo.md"}, &proto.Empty{}); e != nil {
		t.Fatal(e)
	}
	var tree proto.TreeResult
	if e := c.Call("files.tree", at(""), &tree); e != nil || len(tree.Entries) != 1 || tree.Entries[0].Name != "todo.md" {
		t.Fatalf("tree %+v %v", tree, e)
	}
	// Nothing outside the project's own scratch folder is reached.
	for _, p := range []string{"../config.json", "../../x", "..\\x"} {
		if e := c.Call("files.create", proto.CreateParams{PathParams: at(p), Kind: proto.KindFile}, &proto.Empty{}); e == nil {
			t.Errorf("created %s", p)
		}
	}
	if e := c.Call("files.tree", proto.PathParams{CheckoutParams: proto.CheckoutParams{ProjectID: project.ID, Repo: "sub", Checkout: proto.ScratchCheckout}}, &tree); e == nil || e.Code != proto.CodeInvalid {
		t.Errorf("a repository's scratch files: %v", e)
	}
	if e := c.Call("files.tree", proto.PathParams{CheckoutParams: proto.CheckoutParams{ProjectID: "nope", Checkout: proto.ScratchCheckout}}, &tree); e == nil {
		t.Error("an unknown project's scratch files were listed")
	}
	// Git and the rest name working trees, which the scratch folder is not.
	if _, err := projects.Checkout(scratch); apitest.CodeOf(err) != proto.CodeInvalid {
		t.Errorf("Checkout took the scratch folder: %v", err)
	}
	// They are there for the next host.
	again, err := OpenProjects(state)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := again.Folder(scratch); err != nil || got != dir {
		t.Fatalf("after a restart %s %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "todo.md")); err != nil {
		t.Errorf("after a restart: %v", err)
	}
	if e := c.Call("files.delete", at("todo.md"), &proto.Empty{}); e != nil {
		t.Fatal(e)
	}
	// The rest of the state directory stays refused.
	if !Protected(filepath.Join(state, "config.json")) || Protected(filepath.Join(dir, "a.txt")) {
		t.Error("only the scratch folder is let through")
	}
	// A project no longer kept takes its scratch files with it.
	projects.dropScratch(project.ID)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("scratch folder kept: %v", err)
	}
}

// Scratch files are an Owner's notes: a Watch device can neither list,
// read, search nor watch them, while it still reads the project's files.
func TestAWatchDeviceReadsNoScratchFiles(t *testing.T) {
	state := t.TempDir()
	Protect(state)
	t.Cleanup(func() { Protect(filepath.Join(t.TempDir(), "none")) })
	projects, err := OpenProjects(state)
	if err != nil {
		t.Fatal(err)
	}
	project, err := projects.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := api.New(api.Options{})
	Register(srv, projects, nil)
	owner := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	watch := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	scratch := proto.CheckoutParams{ProjectID: project.ID, Checkout: proto.ScratchCheckout}
	if e := owner.Call("files.create", proto.CreateParams{PathParams: proto.PathParams{CheckoutParams: scratch, Path: "notes.md"}, Kind: proto.KindFile, Content: "secret\n"}, &proto.Empty{}); e != nil {
		t.Fatal(e)
	}
	refused := func(method string, params any) {
		t.Helper()
		e := watch.Call(method, params, &struct{}{})
		if e == nil || e.Code != proto.CodeForbidden || !strings.Contains(e.Message, "watch") {
			t.Errorf("%s: %v, want a refusal that names watch", method, e)
		}
	}
	refused("files.tree", proto.PathParams{CheckoutParams: scratch})
	refused("files.names", scratch)
	refused("files.find", proto.FindParams{CheckoutParams: scratch})
	refused("files.read", proto.ReadParams{PathParams: proto.PathParams{CheckoutParams: scratch, Path: "notes.md"}})
	refused("files.search", proto.SearchParams{CheckoutParams: scratch, Query: "secret"})
	refused("files.watch", scratch)
	var tree proto.TreeResult
	if e := watch.Call("files.tree", proto.PathParams{CheckoutParams: proto.CheckoutParams{ProjectID: project.ID}}, &tree); e != nil {
		t.Errorf("the project's own files: %v", e)
	}
	if e := owner.Call("files.tree", proto.PathParams{CheckoutParams: scratch}, &tree); e != nil || len(tree.Entries) != 1 {
		t.Errorf("the Owner's scratch files: %+v %v", tree, e)
	}
}

// A project rooted above the state directory, such as the home folder or a
// dotfiles repository, holds the scratch folder as plain files. A Watch
// device reads none of them that way either: not by path, through a link,
// in a listing or in a search.
func TestAWatchDeviceReadsNoScratchFilesThroughAProjectAboveThem(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "config", "flockdeck-ide")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	Protect(state)
	t.Cleanup(func() { Protect(filepath.Join(t.TempDir(), "none")) })
	projects, err := OpenProjects(state)
	if err != nil {
		t.Fatal(err)
	}
	project, err := projects.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	srv := api.New(api.Options{})
	Register(srv, projects, nil)
	owner := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	watch := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	scratch := proto.CheckoutParams{ProjectID: project.ID, Checkout: proto.ScratchCheckout}
	if e := owner.Call("files.create", proto.CreateParams{PathParams: proto.PathParams{CheckoutParams: scratch, Path: "notes.md"}, Kind: proto.KindFile, Content: "secret\n"}, &proto.Empty{}); e != nil {
		t.Fatal(e)
	}
	if err := os.WriteFile(filepath.Join(home, "plain.md"), []byte("secret too\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	inside := "config/flockdeck-ide/scratch/" + project.ID
	paths := []string{inside + "/notes.md"}
	if err := os.Symlink(filepath.Join(state, "scratch", project.ID), filepath.Join(home, "notes")); err == nil {
		paths = append(paths, "notes/notes.md")
	} else {
		t.Logf("no links here: %v", err)
	}
	in := proto.CheckoutParams{ProjectID: project.ID}
	for _, p := range paths {
		e := watch.Call("files.read", proto.ReadParams{PathParams: proto.PathParams{CheckoutParams: in, Path: p}}, &proto.ReadResult{})
		if e == nil || e.Code != proto.CodeForbidden {
			t.Errorf("read %s: %v, want forbidden", p, e)
		}
	}
	if e := watch.Call("files.tree", proto.PathParams{CheckoutParams: in, Path: inside}, &proto.TreeResult{}); e == nil || e.Code != proto.CodeForbidden {
		t.Errorf("listed the scratch folder: %v, want forbidden", e)
	}
	var names proto.NamesResult
	if e := watch.Call("files.names", in, &names); e != nil {
		t.Fatal(e)
	}
	for _, n := range names.Paths {
		if strings.Contains(n, "scratch") || strings.HasPrefix(n, "notes/") {
			t.Errorf("names listed %s", n)
		}
	}
	if !slices.Contains(names.Paths, "plain.md") {
		t.Errorf("names left out the project's own file: %v", names.Paths)
	}
	// The Owner still reads them as before.
	if e := owner.Call("files.read", proto.ReadParams{PathParams: proto.PathParams{CheckoutParams: in, Path: inside + "/notes.md"}}, &proto.ReadResult{}); e != nil {
		t.Errorf("the Owner: %v", e)
	}
}
