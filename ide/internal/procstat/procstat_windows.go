package procstat

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGetProcessHandleCount = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessHandleCount")

// threadHandles is how many handles Windows counts for each thread the Go
// runtime starts. The runtime keeps its threads, so these are not leaks.
const threadHandles = 8

// Handles is how many handles this process holds, or -1.
func Handles() int {
	var n uint32
	if r, _, _ := procGetProcessHandleCount.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&n))); r == 0 {
		return -1
	}
	return int(n)
}

// Threads is how many threads this process has, or -1.
func Threads() int {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return -1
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
