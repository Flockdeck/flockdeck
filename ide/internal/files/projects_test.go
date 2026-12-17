package files

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/statefile/statefiletest"
	"github.com/jmwri/flockdeck/ide/proto"
)

func TestADamagedProjectListIsKeptAside(t *testing.T) {
	dir := t.TempDir()
	movedAside := statefiletest.Damage(t, filepath.Join(dir, "config.json"))
	p, err := OpenProjects(dir)
	if err != nil || len(p.list) != 0 {
		t.Fatalf("%v %v", p, err)
	}
	movedAside()
}

// A config.json that is JSON but holds a list of the wrong shape is kept aside
// too, whole, with the keys of other settings in it.
func TestAProjectListOfTheWrongShapeIsKeptAside(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	data := `{"projects":"not a list","other":1}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := OpenProjects(dir)
	if err != nil || len(p.list) != 0 {
		t.Fatalf("%v %v", p, err)
	}
	kept, _ := filepath.Glob(path + ".damaged-*")
	if len(kept) != 1 {
		t.Fatalf("not kept aside: %v", kept)
	}
	if b, _ := os.ReadFile(kept[0]); string(b) != data {
		t.Errorf("kept %q", b)
	}
}

// A folder that cannot be opened is refused with the path as the machine
// read it, ~ filled in, and what to do next.
func TestOpeningAFolderThatIsNotThereSaysWhereItLookedAndWhatToDo(t *testing.T) {
	p, err := OpenProjects(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "gone")
	for path, want := range map[string]string{
		"code/app": "give the folder's full path, such as ~/code/app",
		missing:    "there is no folder at " + missing + ". Check the path, or use Choose folder... to pick it",
		file:       file + " is a file. Give the folder it is in",
	} {
		_, err := p.Open(path)
		var coded *proto.Error
		if !errors.As(err, &coded) || coded.Message != want {
			t.Errorf("Open(%q) = %v, want %q", path, err, want)
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder")
	}
	_, err = p.Open("~/flockdeck-no-such-folder-" + t.Name())
	if err == nil || !strings.Contains(err.Error(), filepath.Join(home, "flockdeck-no-such-folder-"+t.Name())) {
		t.Errorf("a path from ~ names where it looked: %v", err)
	}
}
