package term

import (
	"runtime"
	"testing"
	"time"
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

// threadCount is how many threads this process has.
func threadCount(t *testing.T) int {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(snap)
	pid := windows.GetCurrentProcessId()
	n := 0
	e := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err := windows.Thread32First(snap, &e); err == nil; err = windows.Thread32Next(snap, &e) {
		if e.OwnerProcessID == pid {
			n++
		}
	}
	return n
}

// settledHandles is the handle count once it holds still: the runtime's
// threads, and a terminal of an earlier test still closing, move it too.
func settledHandles(t *testing.T) int {
	t.Helper()
	runtime.GC()
	last := handleCount(t)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
		n := handleCount(t)
		if n == last {
			return n
		}
		last = n
	}
	return last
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
	for range 5 { // what the first ones set up for the rest
		cycle()
	}
	// Each thread the runtime starts holds 6 handles, and it starts some
	// while the terminals come and go: those are taken out. The leak is n.
	const n, perThread = 60, 6
	beforeHandles, beforeThreads := settledHandles(t), threadCount(t)
	for range n {
		cycle()
	}
	afterHandles, afterThreads := settledHandles(t), threadCount(t)
	before, after := beforeHandles-perThread*beforeThreads, afterHandles-perThread*afterThreads
	t.Logf("before %d terminals started and closed: %d handles, %d threads; after: %d, %d", n, beforeHandles, beforeThreads, afterHandles, afterThreads)
	if after-before >= n/3 {
		t.Errorf("%d handles not of threads after %d terminals started and closed, %d before", after, n, before)
	}
}
