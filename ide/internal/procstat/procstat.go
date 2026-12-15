// Package procstat counts what this process holds, for tests that run a host
// for a long time and look for what grows.
package procstat

import "runtime"

// Sample is what the process holds at one moment.
type Sample struct {
	HeapKB, HeapObjects uint64
	Goroutines          int
	Handles, Threads    int // -1 where the system does not say
}

// Now collects garbage, then samples the process.
func Now() Sample {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return Sample{
		HeapKB: m.HeapInuse >> 10, HeapObjects: m.HeapObjects,
		Goroutines: runtime.NumGoroutine(), Handles: Handles(), Threads: Threads(),
	}
}
