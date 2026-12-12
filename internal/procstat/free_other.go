//go:build !linux && !darwin && !windows

package procstat

// Free is not known here.
func Free() (uint64, error) { return 0, errNoFree }
