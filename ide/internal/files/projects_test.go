package files

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/statefile/statefiletest"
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
