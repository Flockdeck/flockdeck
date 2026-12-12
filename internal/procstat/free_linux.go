package procstat

import "os"

// Free is the memory a new program can have now, in bytes.
func Free() (uint64, error) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	return meminfoAvailable(string(b))
}
