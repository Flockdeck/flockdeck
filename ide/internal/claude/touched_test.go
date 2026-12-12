package claude

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A session names each file it changed once, and at most maxTouched of them,
// so a session that rewrites a whole tree holds a bounded list.
func TestTheFilesASessionTouchedAreBounded(t *testing.T) {
	dir := t.TempDir()
	s := &session{Session: proto.Session{Checkout: dir}}
	for i := range maxTouched + 100 {
		s.touch(filepath.Join(dir, "src", fmt.Sprintf("f%04d.go", i)))
		s.touch(filepath.Join(dir, "src", "f0000.go"))
	}
	if len(s.FilesTouched) != maxTouched {
		t.Fatalf("%d files kept", len(s.FilesTouched))
	}
	if s.FilesTouched[0] != "src/f0000.go" || s.FilesTouched[1] != "src/f0001.go" {
		t.Errorf("kept %v", s.FilesTouched[:2])
	}
}
