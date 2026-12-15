package debug

import (
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/statefile/statefiletest"
)

func TestDamagedBreakpointsAreKeptAside(t *testing.T) {
	f := BreakpointFile(filepath.Join(t.TempDir(), "breakpoints.json"))
	movedAside := statefiletest.Damage(t, string(f))
	all, err := f.Load()
	if err != nil || len(all) != 0 {
		t.Fatalf("%v %v", all, err)
	}
	movedAside()
}
