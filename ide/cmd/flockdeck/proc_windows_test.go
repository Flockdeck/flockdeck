package main

import "syscall"

const (
	synchronize    = 0x00100000
	suspendResume  = 0x0800
	processWaitNow = 0
)

var ntdll = syscall.NewLazyDLL("ntdll.dll")

// alive reports whether the process pid is running.
func alive(pid int) bool {
	h, err := syscall.OpenProcess(synchronize, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	ev, err := syscall.WaitForSingleObject(h, processWaitNow)
	return err == nil && ev == syscall.WAIT_TIMEOUT
}

// freeze stops every thread of the process pid, as a computer going to sleep
// does, or with stop false starts them again.
func freeze(pid int, stop bool) error {
	h, err := syscall.OpenProcess(suspendResume, false, uint32(pid))
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)
	call := ntdll.NewProc("NtResumeProcess")
	if stop {
		call = ntdll.NewProc("NtSuspendProcess")
	}
	if status, _, _ := call.Call(uintptr(h)); status != 0 {
		return syscall.Errno(status)
	}
	return nil
}
