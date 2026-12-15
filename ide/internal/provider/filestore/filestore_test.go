package filestore

import (
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/statefile/statefiletest"
)

func TestDamagedProvidersAreKeptAside(t *testing.T) {
	f := In(t.TempDir())
	movedAside := statefiletest.Damage(t, f.path)
	list, err := f.Load()
	if err != nil || len(list) != 0 {
		t.Fatalf("%v %v", list, err)
	}
	movedAside()
}
