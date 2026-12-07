//go:build !windows && !linux

package claude

func procMetrics(int) (procMetric, bool) { return procMetric{}, false }
