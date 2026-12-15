package sysproc

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// A folder too long for Windows to start a program in is named, with its
// length and what to do, and the error is still the one Windows gave.
func TestAFolderTooLongToStartInIsExplained(t *testing.T) {
	long := `C:\Users\` + strings.Repeat("a", 260)
	err := StartError("windows", long, &os.PathError{Op: "fork/exec", Path: "git.exe", Err: errDirectory})
	if !errors.Is(err, errDirectory) || !strings.Contains(err.Error(), "269 characters") || !strings.Contains(err.Error(), "shorter path") {
		t.Errorf("long folder: %v", err)
	}
	// Each character outside the BMP is two UTF-16 units.
	if err := StartError("windows", `C:\`+strings.Repeat("😀", 128), errDirectory); !strings.Contains(err.Error(), "259 characters") {
		t.Errorf("counted in UTF-16 units: %v", err)
	}
	for _, c := range []struct {
		goos, dir string
		err       error
	}{
		{"windows", `C:\short`, errDirectory},
		{"windows", long, os.ErrNotExist},
		{"linux", long, errDirectory},
		{"windows", long, nil},
	} {
		if got := StartError(c.goos, c.dir, c.err); got != c.err {
			t.Errorf("%s %d %v: %v", c.goos, len(c.dir), c.err, got)
		}
	}
}
