//go:build !windows

package proctree

import (
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
)

// ignoreHangups makes this process one a terminal closing does not end.
func ignoreHangups() { signal.Ignore(syscall.SIGHUP) }

// endProcess ends a process a test started.
func endProcess(pid int) { _ = syscall.Kill(pid, syscall.SIGKILL) }

// alive reports whether a process is still running. A zombie is not: it has
// ended, and only waits for whoever inherited it to notice.
func alive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		// macOS has no /proc. A child ended while its parent runs is a zombie
		// until the parent waits, which the test's parent never does.
		out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
		return err != nil || !strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
	}
	stat := string(raw)
	state := strings.TrimSpace(stat[strings.LastIndexByte(stat, ')')+1:])
	return !strings.HasPrefix(state, "Z")
}
