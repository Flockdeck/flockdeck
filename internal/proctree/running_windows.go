package proctree

import (
	"syscall"
	"unsafe"
)

// Running reports whether a process of the program name runs, and whether
// that could be told at all.
func Running(name string) (running, known bool) {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, false
	}
	defer syscall.CloseHandle(snap)
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	if err := syscall.Process32First(snap, &e); err != nil {
		return false, false
	}
	for {
		if sameName(syscall.UTF16ToString(e.ExeFile[:]), name, "windows") {
			return true, true
		}
		if err := syscall.Process32Next(snap, &e); err != nil {
			return false, true
		}
	}
}
