package claude

import (
	"syscall"
	"time"
	"unsafe"

	"github.com/jmwri/flockdeck/internal/proctree"
)

var procMemoryInfo = syscall.NewLazyDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

// memoryCounters is PROCESS_MEMORY_COUNTERS. The call writes all of it.
type memoryCounters struct {
	CB             uint32
	PageFaultCount uint32
	PeakWorkingSet uintptr
	WorkingSet     uintptr
	Rest           [6]uintptr
}

func procMetrics(pid int) (procMetric, bool) {
	const queryLimitedInformation = 0x1000
	h, err := syscall.OpenProcess(queryLimitedInformation, false, uint32(pid))
	if err != nil {
		return procMetric{}, false
	}
	defer syscall.CloseHandle(h)
	var creation, exit, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(h, &creation, &exit, &kernel, &user); err != nil {
		return procMetric{}, false
	}
	m := procMetric{
		// A file time counts hundreds of nanoseconds.
		cpu:     time.Duration(proctree.FiletimeTicks(kernel)+proctree.FiletimeTicks(user)) * 100,
		started: uint64(proctree.FiletimeTicks(creation)),
	}
	c := memoryCounters{}
	c.CB = uint32(unsafe.Sizeof(c))
	if r, _, _ := procMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&c)), uintptr(c.CB)); r != 0 {
		m.rss = uint64(c.WorkingSet)
	}
	return m, true
}
