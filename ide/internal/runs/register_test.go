package runs

import (
	"context"
	"github.com/jmwri/flockdeck/ide/internal/statefile/statefiletest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

type started struct {
	project, dir, title, command string
	env                          []string
}

type fakeTerminals struct {
	runs   []started
	closed []string
}

func (f *fakeTerminals) Run(project, dir, title, command string, env []string, cols, rows int) (proto.Terminal, error) {
	f.runs = append(f.runs, started{project, dir, title, command, env})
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
	if err := os.WriteFile(filepath.Join(checkout, ".env"), []byte("# local\nPORT=8080\nexport MODE='dev'\n"), 0o600); err != nil {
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
	if e := owner.Call("runs.save", proto.RunSaveParams{ProjectID: "p", Run: proto.RunConfig{Name: "Tests", Command: "go test ./...", Folder: "app", EnvFile: ".env", Env: []proto.EnvVar{{Name: "MODE", Value: "test"}, {Name: "TOKEN", Value: "s3cret"}}}}, &saved); e != nil {
		t.Fatal(e)
	}
	if e := owner.Call("runs.save", proto.RunSaveParams{ProjectID: "q", Run: proto.RunConfig{Name: "x", Command: "y"}}, nil); e == nil || e.Code != proto.CodeNotFound {
		t.Errorf("saved to a project that is not open: %v", e)
	}
	var list proto.RunList
	if e := owner.Call("runs.list", proto.ProjectParams{ProjectID: "p"}, &list); e != nil || len(list.Runs) != 1 || !reflect.DeepEqual(list.Runs[0], saved) {
		t.Fatalf("owner lists %+v %v", list, e)
	}
	// A command or a variable can hold a secret, so a watching device sees
	// only the names.
	hidden := saved
	hidden.Command, hidden.Env = "", nil
	list = proto.RunList{}
	if e := watcher.Call("runs.list", proto.ProjectParams{ProjectID: "p"}, &list); e != nil || len(list.Runs) != 1 || !reflect.DeepEqual(list.Runs[0], hidden) {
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
	// The env file's variables come first, and the configuration's own win.
	want := started{"p", filepath.Join(checkout, "app"), "Tests", "go test ./...", []string{"PORT=8080", "MODE=dev", "MODE=test", "TOKEN=s3cret"}}
	if term.ID != "t1" || len(terms.runs) != 1 || !reflect.DeepEqual(terms.runs[0], want) || !slices.Equal(terms.closed, []string{"p t0"}) {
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

// A runs.json that could not be read is moved aside and the list starts
// empty. An owner is told where the file went until it says it has seen it;
// a watching device is never told.
func TestUnreadableConfigurationsAreSaidOnceToAnOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.json")
	movedAside := statefiletest.Damage(t, path)
	b, err := Open(File(path))
	if err != nil {
		t.Fatal(err)
	}
	movedAside()
	srv := api.New(api.Options{})
	Register(srv, b, Deps{
		Resolve:   func(proto.CheckoutParams) (string, error) { return t.TempDir(), nil },
		Folder:    files.Folder,
		Terminals: &fakeTerminals{},
		Record:    func(context.Context, string, string) {},
		Broadcast: func(string, any) {},
	})
	owner := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	watcher := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	var list proto.RunList
	if e := watcher.Call("runs.list", proto.ProjectParams{ProjectID: "p"}, &list); e != nil || list.Unreadable != "" {
		t.Fatalf("a watcher was told: %+v %v", list, e)
	}
	if e := owner.Call("runs.list", proto.ProjectParams{ProjectID: "p"}, &list); e != nil || len(list.Runs) != 0 || !strings.HasPrefix(filepath.Base(list.Unreadable), "runs.json.damaged-") {
		t.Fatalf("owner: %+v %v", list, e)
	}
	if e := watcher.Call("runs.told", proto.Empty{}, nil); e == nil || e.Code != proto.CodeForbidden {
		t.Errorf("a watcher said it was told: %v", e)
	}
	if e := owner.Call("runs.told", proto.Empty{}, nil); e != nil {
		t.Fatal(e)
	}
	list = proto.RunList{}
	if e := owner.Call("runs.list", proto.ProjectParams{ProjectID: "p"}, &list); e != nil || list.Unreadable != "" {
		t.Errorf("told again: %+v %v", list, e)
	}
}
