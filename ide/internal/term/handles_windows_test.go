package term

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGetProcessHandleCount = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessHandleCount")

func handleCount(t *testing.T) int {
	var n uint32
	if r, _, err := procGetProcessHandleCount.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&n))); r == 0 {
		t.Fatal(err)
	}
	return int(n)
}

// Terminals that start and close leave no handle open in the host. go-pty
// v0.2.3 left the process handle of each one open, so a host that ran for
// days held thousands.
func TestTerminalsThatStartAndCloseLeaveNoHandleOpen(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	dir := t.TempDir()
	cycle := func() {
		term, err := m.Start(Spec{Dir: dir, Argv: []string{"cmd.exe"}})
		if err != nil {
			t.Fatal(err)
		}
		term.Close()
		<-term.done
	}
	cycle() // what the first one sets up for the rest
	before := handleCount(t)
	const n = 30
	for range n {
		cycle()
	}
	// A few may come and go with the runtime's own threads.
	if after := handleCount(t); after-before >= n/2 {
		t.Errorf("%d handles after %d terminals started and closed, %d before", after, n, before)
	}
}
