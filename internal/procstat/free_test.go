package procstat

import (
	"runtime"
	"testing"
)

func TestFreeIsReadFromMeminfo(t *testing.T) {
	got, err := meminfoAvailable("MemTotal:       32768000 kB\nMemFree:         1000000 kB\nMemAvailable:    8000000 kB\n")
	if err != nil || got != 8000000<<10 {
		t.Errorf("%d %v", got, err)
	}
	if _, err := meminfoAvailable("MemTotal: 1 kB\n"); err == nil {
		t.Error("no MemAvailable was read as a figure")
	}
}

func TestFreeIsReadFromVMStat(t *testing.T) {
	const out = `Mach Virtual Memory Statistics: (page size of 16384 bytes)
Pages free:                               10000.
Pages active:                            500000.
Pages inactive:                           20000.
Pages speculative:                         3000.
Pages throttled:                              0.
Pages wired down:                        100000.
Pages purgeable:                           1000.
`
	got, err := vmStatFree(out)
	if want := uint64(10000+20000+3000+1000) * 16384; err != nil || got != want {
		t.Errorf("%d, want %d, %v", got, want, err)
	}
	if _, err := vmStatFree("nothing"); err == nil {
		t.Error("output with no page size was read")
	}
}

// The real figure on this machine is something, and less than a terabyte.
func TestFreeIsKnownHere(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("not known here")
	}
	got, err := Free()
	if err != nil || got == 0 || got > 1<<40 {
		t.Errorf("%d %v", got, err)
	}
}
