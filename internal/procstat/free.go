package procstat

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// errNoFree is Free where the system does not say.
var errNoFree = errors.New("procstat: free memory is not known here")

// meminfoAvailable is MemAvailable from /proc/meminfo, in bytes: what Linux
// can give a new program without swapping, counting caches it can drop.
func meminfoAvailable(text string) (uint64, error) {
	for line := range strings.SplitSeq(text, "\n") {
		rest, ok := strings.CutPrefix(line, "MemAvailable:")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			break
		}
		kb, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			break
		}
		return kb << 10, nil
	}
	return 0, errNoFree
}

var (
	vmPageSize = regexp.MustCompile(`page size of (\d+) bytes`)
	vmPages    = regexp.MustCompile(`(?m)^Pages (free|inactive|speculative|purgeable):\s+(\d+)\.`)
)

// vmStatFree is what macOS can give a new program, in bytes, from vm_stat:
// its free, inactive, speculative and purgeable pages.
func vmStatFree(text string) (uint64, error) {
	size := vmPageSize.FindStringSubmatch(text)
	if size == nil {
		return 0, errNoFree
	}
	page, err := strconv.ParseUint(size[1], 10, 64)
	if err != nil {
		return 0, errNoFree
	}
	var pages uint64
	found := false
	for _, m := range vmPages.FindAllStringSubmatch(text, -1) {
		n, err := strconv.ParseUint(m[2], 10, 64)
		if err != nil {
			return 0, errNoFree
		}
		pages += n
		found = true
	}
	if !found {
		return 0, errNoFree
	}
	return pages * page, nil
}
