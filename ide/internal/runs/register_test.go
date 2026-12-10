package runs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

type started struct{ project, dir, title, command string }

type fakeTerminals struct {
	runs   []started
	closed []string
}

func (f *fakeTerminals) Run(project, dir, title, command string, cols, rows int) (proto.Terminal, error) {
	f.runs = append(f.runs, started{project, dir, title, command})
	return proto.Terminal{ID: "t1", Title: title, Cols: cols, Rows: rows}, nil
}

func (f *fakeTerminals) Close(project, id string) { f.closed = append(f.closed, project+" "+id) }

// Over a connection: an owner saves a configuration, which every client is
// told of and the audit log keeps, and runs it in its folder of the checkout,
// closing the terminal of the earlier run. A watching device lists only.
func TestRunMethods(t *testing.T) {
	checkout := t.TempDir()
	if err := os.MkdirAll(filepath.Join(checkout, "app"), 0o700); err != nil {
		t.Fatal(err)
	}
	terms := &fakeTerminals{}
	var events, audit []string
	srv := api.New(api.Options{})
	Register(srv, open(t, filepath.Join(t.TempDir(), "runs.json")), Deps{
		Resolve: func(p proto.CheckoutParams) (string, error) {
			if p.ProjectID != "p" {
				return "", api.Errorf(proto.CodeNotFound, "no such project")
			}
			return checkout, nil
		},
		Folder:    files.Folder,
		Terminals: terms,
		Record:    func(_ context.Context, action, target string) { audit = append(audit, action+" "+target) },
		Broadcast: func(event string, data any) { events = append(events, event+" "+data.(proto.ProjectParams).ProjectID) },
	})
	owner := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	watcher := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)

	var saved proto.RunConfig
	if e := owner.Call("runs.save", proto.RunSaveParams{ProjectID: "p", Run: proto.RunConfig{Name: "Tests", Command: "go test ./...", Folder: "app"}}, &saved); e != nil {
		t.Fatal(e)
	}
	if e := owner.Call("runs.save", proto.RunSaveParams{ProjectID: "q", Run: proto.RunConfig{Name: "x", Command: "y"}}, nil); e == nil || e.Code != proto.CodeNotFound {
		t.Errorf("saved to a project that is not open: %v", e)
	}
	var list proto.RunList
	if e := owner.Call("runs.list", proto.ProjectParams{ProjectID: "p"}, &list); e != nil || len(list.Runs) != 1 || list.Runs[0] != saved {
		t.Fatalf("owner lists %+v %v", list, e)
	}
	// A command can hold a secret, so a watching device sees only the names.
	hidden := saved
	hidden.Command = ""
	if e := watcher.Call("runs.list", proto.ProjectParams{ProjectID: "p"}, &list); e != nil || len(list.Runs) != 1 || list.Runs[0] != hidden {
		t.Fatalf("watcher lists %+v %v", list, e)
	}
	if e := watcher.Call("runs.start", proto.RunStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, ID: saved.ID}, nil); e == nil || e.Code != proto.CodeForbidden {
		t.Errorf("a watching device ran a command: %v", e)
	}

	var term proto.Terminal
	start := proto.RunStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, ID: saved.ID, Command: saved.Command, Cols: 90, Rows: 20, Replace: "t0"}
	if e := owner.Call("runs.start", start, &term); e != nil {
		t.Fatal(e)
	}
	want := started{"p", filepath.Join(checkout, "app"), "Tests", "go test ./..."}
	if term.ID != "t1" || len(terms.runs) != 1 || terms.runs[0] != want || !slices.Equal(terms.closed, []string{"p t0"}) {
		t.Fatalf("ran %+v, closed %v, got %+v", terms.runs, terms.closed, term)
	}

	// A rerun types only the command as it was shown: once another device
	// changes it, the run is refused until the new one is seen.
	changed := saved
	changed.Command = "go test -run X ./..."
	if e := owner.Call("runs.save", proto.RunSaveParams{ProjectID: "p", Run: changed}, nil); e != nil {
		t.Fatal(e)
	}
	if e := owner.Call("runs.start", start, nil); e == nil || e.Code != proto.CodeConflict || len(terms.runs) != 1 {
		t.Errorf("reran a changed command: %v", e)
	}
	saved.Folder = "missing"
	if e := owner.Call("runs.save", proto.RunSaveParams{ProjectID: "p", Run: saved}, nil); e != nil {
		t.Fatal(e)
	}
	if e := owner.Call("runs.start", start, nil); e == nil || len(terms.runs) != 1 {
		t.Errorf("ran in a folder that is not there: %v", e)
	}
	if e := owner.Call("runs.delete", proto.RunParams{ProjectID: "p", ID: saved.ID}, nil); e != nil {
		t.Fatal(e)
	}
	if e := owner.Call("runs.start", start, nil); e == nil || e.Code != proto.CodeNotFound {
		t.Errorf("ran a deleted configuration: %v", e)
	}
	if want := []string{"runs.changed p", "runs.changed p", "runs.changed p", "runs.changed p"}; !slices.Equal(events, want) {
		t.Errorf("events %v", events)
	}
	if want := []string{"run save Tests: go test ./...", "run start Tests: go test ./...", "run save Tests: go test -run X ./...", "run save Tests: go test ./...", "run delete Tests"}; !slices.Equal(audit, want) {
		t.Errorf("audit %v", audit)
	}
}
