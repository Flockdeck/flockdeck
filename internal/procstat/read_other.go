//go:build !windows && !linux

package procstat

func Read(int) (Metric, bool) { return Metric{}, false }
