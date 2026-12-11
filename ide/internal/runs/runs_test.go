package runs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func codeOf(err error) proto.Code {
	var e *proto.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func open(t *testing.T, path string) *Book {
	t.Helper()
	b, err := Open(File(path))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A configuration is kept per project, in order, across a restart; saving one
// with its id replaces it, and deleting it twice is no error.
func TestConfigurationsAreKeptPerProject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.json")
	b := open(t, path)
	tests, err := b.Save("p1", proto.RunConfig{Name: " Tests ", Command: " go test ./... ", Folder: "/app/"})
	if err != nil || tests.ID == "" || tests.Name != "Tests" || tests.Command != "go test ./..." || tests.Folder != "app" {
		t.Fatalf("saved %+v %v", tests, err)
	}
	build, _ := b.Save("p1", proto.RunConfig{Name: "Build", Command: "make"})
	if _, err := b.Save("p2", proto.RunConfig{Name: "Other", Command: "x"}); err != nil {
		t.Fatal(err)
	}
	tests.Command = "go test -short ./..."
	if _, err := b.Save("p1", tests); err != nil {
		t.Fatal(err)
	}
	again := open(t, path)
	if got := again.List("p1"); len(got) != 2 || got[0] != tests || got[1] != build {
		t.Fatalf("after a restart %+v", got)
	}
	if _, err := b.Save("p1", proto.RunConfig{ID: "gone", Name: "x", Command: "y"}); codeOf(err) != proto.CodeNotFound {
		t.Errorf("saving an unknown id: %v", err)
	}
	for range 2 {
		if err := b.Delete("p1", build.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := open(t, path).List("p1"); len(got) != 1 || got[0].ID != tests.ID {
		t.Errorf("after delete %+v", got)
	}
}

// A configuration is one line of plain text with a folder inside the
// checkout, and a project keeps at most MaxRuns.
func TestConfigurationsAreChecked(t *testing.T) {
	b := open(t, filepath.Join(t.TempDir(), "runs.json"))
	for _, r := range []proto.RunConfig{
		{Name: "", Command: "x"},
		{Name: "x", Command: " "},
		{Name: "x", Command: "make\nrm -rf ~"},
		{Name: "x", Command: "make \x1b[A"},
		{Name: "x\ty", Command: "make"},
		{Name: strings.Repeat("n", proto.MaxRunName+1), Command: "make"},
		{Name: "x", Command: strings.Repeat("c", proto.MaxRunCommand+1)},
		{Name: "x", Command: "make", Folder: "../elsewhere"},
		{Name: "x", Command: "make", Folder: `a\b`},
	} {
		if _, err := b.Save("p", r); err == nil {
			t.Errorf("%+v was kept", r)
		}
	}
	if len(b.List("p")) != 0 {
		t.Fatal("a refused configuration was kept")
	}
	for i := range proto.MaxRuns {
		if _, err := b.Save("p", proto.RunConfig{Name: "r", Command: strings.Repeat("x", i+1)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Save("p", proto.RunConfig{Name: "one more", Command: "x"}); codeOf(err) != proto.CodeTooLarge {
		t.Errorf("past the limit: %v", err)
	}
}

// A store that cannot save leaves the configurations as they were.
func TestAFailedSaveKeepsNothing(t *testing.T) {
	b, err := Open(&brokenStore{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Save("p", proto.RunConfig{Name: "x", Command: "y"}); err == nil || len(b.List("p")) != 0 {
		t.Errorf("err %v, list %+v", err, b.List("p"))
	}
}

type brokenStore struct{}

func (*brokenStore) Load() (map[string][]proto.RunConfig, string, error) { return nil, "", nil }
func (*brokenStore) Save(map[string][]proto.RunConfig) error             { return errors.New("disk full") }

// A removed project's configurations go, and those of projects still known
// stay.
func TestForgetDropsTheConfigurationsOfRemovedProjects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.json")
	b := open(t, path)
	for _, project := range []string{"kept", "gone"} {
		if _, err := b.Save(project, proto.RunConfig{Name: "Tests", Command: "go test ./..."}); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Forget(func(project string) bool { return project == "kept" }); err != nil {
		t.Fatal(err)
	}
	if len(b.List("kept")) != 1 || len(b.List("gone")) != 0 {
		t.Fatalf("kept %v, gone %v", b.List("kept"), b.List("gone"))
	}
	if again := open(t, path); len(again.List("gone")) != 0 {
		t.Error("the removed project's configurations are still in runs.json")
	}
}
