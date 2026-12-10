//go:build windows

package proctree

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// awayParent is a mode of this binary: it starts a "child" that leaves its job,
// as Flockdeck's window and host do, writes the child's id and waits.
const awayParent = "away-parent"

func init() {
	if os.Getenv(treeEnv) != awayParent {
		return
	}
	child := exec.Command(os.Args[0])
	child.Env = append(os.Environ(), treeEnv+"=child")
	child.Dir = os.TempDir()
	child.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x01000000} // CREATE_BREAKAWAY_FROM_JOB
	if err := child.Start(); err != nil {
		fmt.Println("start the child:", err)
		os.Exit(2)
	}
	file := os.Getenv(treePIDEnv)
	if err := os.WriteFile(file+".tmp", []byte(strconv.Itoa(child.Process.Pid)), 0o600); err == nil {
		_ = os.Rename(file+".tmp", file)
	}
	time.Sleep(time.Hour)
	os.Exit(0)
}

// A process in a pane's job may start one that leaves it, by asking. The one
// that left is not ended with the job, even one that dies abruptly.
func TestAProcessThatAsksLeavesThePaneJob(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	cmd := exec.Command(os.Args[0])
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), treeEnv+"="+awayParent, treePIDEnv+"="+pidFile)
	tree, err := Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { endProcess(cmd.Process.Pid); _ = cmd.Wait() })
	var child int
	for deadline := time.Now().Add(10 * time.Second); child == 0; {
		if b, err := os.ReadFile(pidFile); err == nil {
			child, _ = strconv.Atoi(string(b))
		}
		if time.Now().After(deadline) {
			t.Fatal("the parent did not start its child; a job that refuses breakaway makes the start fail")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Cleanup(func() { endProcess(child) })

	tree.mu.Lock()
	job := tree.tree.job
	tree.tree.job = 0
	tree.mu.Unlock()
	if job == 0 {
		t.Fatal("the process could not be put in a job")
	}
	// As if Flockdeck died: the job goes with the limit still set.
	if err := syscall.CloseHandle(job); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); alive(cmd.Process.Pid); {
		if time.Now().After(deadline) {
			t.Fatal("the job's own process outlived the job")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !alive(child) {
		t.Fatal("the process that left the job was ended with it")
	}
}
