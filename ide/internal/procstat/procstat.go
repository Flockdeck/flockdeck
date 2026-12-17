// Package procstat counts what this process holds, for tests that run a host
// for a long time and look for what grows.
package procstat

import (
	"runtime"
	"time"
)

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

// Counts is the goroutines, open handles and threads of this process, for a
// test that cycles something and checks they come back down.
type Counts struct {
	Goroutines, Handles, Threads int // Handles and Threads are -1 where the system does not say
}

// CountsNow collects garbage, so that closed files are let go, and counts.
func CountsNow() Counts {
	runtime.GC()
	return Counts{Goroutines: runtime.NumGoroutine(), Handles: Handles(), Threads: Threads()}
}

// HandlesOver is how many more handles c holds than base, less those of the
// threads the runtime started since, which it keeps.
func (c Counts) HandlesOver(base Counts) int {
	if c.Handles < 0 || base.Handles < 0 {
		return 0
	}
	more := c.Handles - base.Handles
	if c.Threads > base.Threads && base.Threads >= 0 {
		more -= threadHandles * (c.Threads - base.Threads)
	}
	return more
}

// steady waits up to wait for the counts to hold for hold, so that what is
// still starting is not counted as left over later, and returns them.
func steady(hold, wait time.Duration) Counts {
	last, since := CountsNow(), time.Now()
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		n := CountsNow()
		if n != last {
			last, since = n, time.Now()
		} else if time.Since(since) >= hold {
			return n
		}
	}
	return CountsNow()
}

// settled waits up to wait for the counts to come down to want's, with slack
// more handles allowed, and returns them then.
func settled(want Counts, slack int, wait time.Duration) Counts {
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if n := CountsNow(); n.Goroutines <= want.Goroutines && n.HandlesOver(want) <= slack {
			return n
		}
	}
	return CountsNow()
}
