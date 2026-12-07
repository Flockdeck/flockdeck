package state

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/internal/store"
	"github.com/jmwri/flockdeck/internal/testiso"
	"github.com/jmwri/flockdeck/internal/testiso/iso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func TestDirIsTheIDEsOwnAndNotTheRealOne(t *testing.T) {
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if got := filepath.Base(dir); got != "flockdeck-ide" {
		t.Errorf("state directory is named %q", got)
	}
	if iso.UnderRealConfig(dir) {
		t.Fatalf("state directory %q is under the real config directory", dir)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("not created: %v", err)
	}
}

// testiso's guard covers the new directory: resolving it against the real
// config directory is refused before anything is made there.
func TestGuardTripsOnTheRealDirectory(t *testing.T) {
	real := iso.RealConfigDir()
	if real == "" {
		t.Skip("no real config directory on this machine")
	}
	defer iso.ResetViolations()
	for _, name := range []string{"APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(name, real)
	}
	t.Setenv("HOME", iso.RealHomeDir())
	if got, err := os.UserConfigDir(); err != nil || got != real {
		t.Skipf("cannot point back at the real config directory here (%q, %v)", got, err)
	}
	if store.DirGuard == nil {
		t.Fatal("the guard is not armed")
	}
	defer func() {
		if recover() == nil {
			t.Error("Dir resolved the real config directory without tripping the guard")
		}
	}()
	_, _ = Dir()
}
