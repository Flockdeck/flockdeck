package gitx

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"strings"
	"testing"
)

// failingFirst makes the first n starts of git fail as fail does, and counts
// every start.
func failingFirst(t *testing.T, n int, fail func(errb *bytes.Buffer) error) *int {
	t.Helper()
	starts := 0
	old, oldPause := launch, memoryPause
	memoryPause = 0
	launch = func(ctx context.Context, dir string, env []string, in io.Reader, out output, errb *bytes.Buffer, args []string) (bool, error) {
		starts++
		if starts <= n {
			return false, fail(errb)
		}
		return startGit(ctx, dir, env, in, out, errb, args)
	}
	t.Cleanup(func() { launch, memoryPause = old, oldPause })
	return &starts
}

// noProcess is creating git's process failing for want of memory.
func noProcess(*bytes.Buffer) error {
	return &fs.PathError{Op: "fork/exec", Path: "git", Err: noMemoryErrors[0]}
}

// A git that could not start for want of memory is started once more, and
// what it does then is the answer: once whether its process was refused or
// it said so itself, and with what it is given to read sent again.
func TestAGitWithNoMemoryToStartInIsStartedOnceMore(t *testing.T) {
	repo := newRepo(t)
	saidSo := func(errb *bytes.Buffer) error {
		errb.WriteString("      0 [main] git 123 fatal error: not enough memory for initialization\n")
		return errors.New("exit status 1")
	}
	for name, fail := range map[string]func(*bytes.Buffer) error{"refused": noProcess, "said so": saidSo} {
		starts := failingFirst(t, 1, fail)
		if out, err := ReadOnly(context.Background(), repo, "rev-parse", "--is-inside-work-tree"); err != nil || strings.TrimSpace(out) != "true" {
			t.Errorf("%s: %q %v", name, out, err)
		}
		if *starts != 2 {
			t.Errorf("%s: started %d times", name, *starts)
		}
	}
	starts := failingFirst(t, 1, noProcess)
	if out, err := ReadOnlyInput(context.Background(), repo, "a\n", 1<<20, "hash-object", "--stdin"); err != nil || strings.TrimSpace(out) != "78981922613b2afb6025042ff6bd878ac1994e85" {
		t.Errorf("with input: %q %v", out, err)
	}
	if *starts != 2 {
		t.Errorf("with input: started %d times", *starts)
	}
}

// Only once: a git that still finds no memory is reported. Nor is git
// started again after another failure.
func TestGitIsStartedAgainOnlyOnceAndOnlyForMemory(t *testing.T) {
	repo := newRepo(t)
	starts := failingFirst(t, 2, noProcess)
	if _, err := ReadOnly(context.Background(), repo, "rev-parse", "HEAD"); !errors.Is(err, noMemoryErrors[0]) {
		t.Errorf("still no memory: %v", err)
	}
	if *starts != 2 {
		t.Errorf("still no memory: started %d times", *starts)
	}
	starts = failingFirst(t, 1, func(*bytes.Buffer) error { return fs.ErrPermission })
	if _, err := ReadOnly(context.Background(), repo, "rev-parse", "HEAD"); err == nil {
		t.Error("another failure was not reported")
	}
	if *starts != 1 {
		t.Errorf("another failure: started %d times", *starts)
	}
}
