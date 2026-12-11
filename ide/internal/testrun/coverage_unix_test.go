//go:build unix

package testrun

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// The tests can leave a FIFO or a link where the report goes. Reading
// either would block the run's end, or read a file the report does not name.
func TestACoverageReportThatIsNotARegularFileIsNotRead(t *testing.T) {
	x := &run{dir: t.TempDir(), modules: map[string]string{"m": ""}}
	fifo := filepath.Join(x.dir, "fifo.out")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(x.dir, "real.out")
	os.WriteFile(real, []byte("mode: set\nm/a.go:1.1,2.1 1 1\n"), 0o600)
	link := filepath.Join(x.dir, "link.out")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for _, report := range []string{fifo, link} {
		if got := readGoProfile(report, x); got.Unread == "" || len(got.Files) != 0 {
			t.Errorf("%s was read: %+v", filepath.Base(report), got)
		}
	}
}
