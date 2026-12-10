package desk

import (
	"fmt"
	"os/exec"
	"syscall"
	"testing"
)

// The window and host leave the job they were started in, and are started
// in it after all where that job does not let them leave.
func TestDetachLeavesTheJobUnlessRefused(t *testing.T) {
	cmd := exec.Command("x")
	Detach(cmd)
	if cmd.SysProcAttr.CreationFlags&createBreakawayFromJob == 0 {
		t.Fatal("no breakaway asked for")
	}
	if !stayInJob(cmd) || cmd.SysProcAttr.CreationFlags&createBreakawayFromJob != 0 || stayInJob(cmd) {
		t.Fatal("breakaway not taken out once")
	}
	if cmd.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatal("lost the no-window flag")
	}
	if !breakawayRefused(fmt.Errorf("fork/exec: %w", syscall.ERROR_ACCESS_DENIED)) || breakawayRefused(syscall.ERROR_FILE_NOT_FOUND) {
		t.Fatal("refusal not told apart")
	}
}
