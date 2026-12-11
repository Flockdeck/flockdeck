package procstat

import (
	"os"
	"strconv"
	"time"

	"github.com/jmwri/flockdeck/internal/proctree"
)

// /proc reports times in ticks of 100 a second on every Linux this runs on.
const clockTick = 100

func Read(pid int) (Metric, bool) {
	// Fields 14 and 15 are user and kernel time, 22 the start, 24 the
	// resident pages.
	f, ok := proctree.Stat(pid)
	if !ok || len(f) < 24 {
		return Metric{}, false
	}
	user, err1 := strconv.ParseInt(f[13], 10, 64)
	kernel, err2 := strconv.ParseInt(f[14], 10, 64)
	started, err3 := strconv.ParseUint(f[21], 10, 64)
	pages, err4 := strconv.ParseInt(f[23], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return Metric{}, false
	}
	return Metric{
		CPU:     time.Duration(user+kernel) * time.Second / clockTick,
		RSS:     uint64(max(pages, 0)) * uint64(os.Getpagesize()),
		Started: started,
	}, true
}
