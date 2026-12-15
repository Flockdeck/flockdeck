package runs

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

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
	if got := again.List("p1"); !reflect.DeepEqual(got, []proto.RunConfig{tests, build}) {
		t.Fatalf("after a restart %+v", got)
	}
	if _, err := b.Save("p1", proto.RunConfig{ID: "gone", Name: "x", Command: "y"}); apitest.CodeOf(err) != proto.CodeNotFound {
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
	if _, err := b.Save("p", proto.RunConfig{Name: "one more", Command: "x"}); apitest.CodeOf(err) != proto.CodeTooLarge {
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

// An env file is read as a .env file is: comments, export, quotes and
// escapes; a line that is not NAME=value is refused with its number.
func TestParseEnvFile(t *testing.T) {
	got, err := ParseEnvFile("# top\r\n\nA=1\nexport B = two words # note\nC='a b # c'\nD=\"x\\ny \\\"q\\\"\"\nE=\n")
	if err != nil {
		t.Fatal(err)
	}
	want := []proto.EnvVar{{Name: "A", Value: "1"}, {Name: "B", Value: "two words"}, {Name: "C", Value: "a b # c"}, {Name: "D", Value: "x\ny \"q\""}, {Name: "E", Value: ""}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
	for _, bad := range []string{"A=1\nnot a line", "1A=x", "A=\"open"} {
		if _, err := ParseEnvFile(bad); err == nil {
			t.Errorf("%q read", bad)
		}
	}
}

// A configuration's variables are names a shell can set, each once, with one
// line of value; its env file is a path inside the checkout.
func TestEnvIsCheckedOnSave(t *testing.T) {
	b := open(t, filepath.Join(t.TempDir(), "runs.json"))
	for _, env := range [][]proto.EnvVar{{{Name: "1X", Value: "a"}}, {{Name: "A", Value: "1"}, {Name: "A", Value: "2"}}, {{Name: "A", Value: "two\nlines"}}} {
		if _, err := b.Save("p", proto.RunConfig{Name: "n", Command: "c", Env: env}); err == nil {
			t.Errorf("saved %v", env)
		}
	}
	if _, err := b.Save("p", proto.RunConfig{Name: "n", Command: "c", EnvFile: "../secrets.env"}); err == nil {
		t.Error("saved an env file outside the checkout")
	}
	if _, err := Environ(t.TempDir(), proto.RunConfig{EnvFile: "missing.env"}); err == nil {
		t.Error("ran with an env file that is not there")
	}
}

// A file Windows PowerShell 5.1 or an older Notepad saved as UTF-8 starts with
// a byte order mark, which is not part of the first name. It was read into
// the name, and the first line refused as not NAME=value.
func TestAnEnvFileWithAByteOrderMarkIsRead(t *testing.T) {
	got, err := ParseEnvFile("\uFEFFA=1\r\nB=2\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != (proto.EnvVar{Name: "A", Value: "1"}) || got[1] != (proto.EnvVar{Name: "B", Value: "2"}) {
		t.Fatalf("read %+v", got)
	}
}
