package proctree

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRunningFindsThisProgramAndNotOneThatIsNot(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no process table here")
	}
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if runtime.GOOS == "linux" && len(name) > 15 {
		name = name[:15]
	}
	if running, known := Running(name); !known || !running {
		t.Errorf("Running(%q) = %v, %v; want this test itself", name, running, known)
	}
	if running, known := Running("no-such-program-flockdeck"); !known || running {
		t.Errorf("Running of nothing = %v, %v", running, known)
	}
}

func TestSameNameOnWindowsIgnoresExeAndCase(t *testing.T) {
	if !sameName("Git.EXE", "git", "windows") || sameName("git.exe", "git", "linux") || !sameName("git", "git", "darwin") {
		t.Error("sameName")
	}
}
