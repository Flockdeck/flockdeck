package proctree

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// What a pane's shell left running is found after the shell has gone: a
// session outlives its leader. A shell in a session of its own starts a
// sleep and exits, and the sleep, now no process's child, is still listed
// as the session's.
func TestTheSessionOfAShellThatEndedIsListed(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "sleep 30 >/dev/null 2>&1 & echo $!")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	orphan, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("the shell printed %q", out)
	}
	t.Cleanup(func() { _ = syscall.Kill(orphan, syscall.SIGKILL) })
	members, err := sessionOf(cmd.Process.Pid)
	if err != nil {
		t.Skipf("the kernel does not list a session's processes: %v", err)
	}
	for _, pid := range members {
		if pid == orphan {
			return
		}
	}
	t.Fatalf("the session of %d lists %v, without %d", cmd.Process.Pid, members, orphan)
}
