package term

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"runtime"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A run configuration's command is typed into a new shell of the project,
// which stays listed under it; Print and Close reach only the project's own shells.
func TestRunnerTypesTheCommandIntoAProjectShell(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	r := Runner{M: m}
	// The arithmetic makes the answer differ from the echo of what was typed.
	command := "echo got-$((6*7))"
	if runtime.GOOS == "windows" {
		command = "Write-Output ('got-' + 6*7)"
	}
	info, tm, out := runShell(t, r, "Tests", command, nil, regexp.MustCompile("got-42"))
	if info.Title != "Tests" {
		t.Errorf("title %q", info.Title)
	}
	if list := m.Shells("p1"); len(list) != 1 || list[0].ID != info.ID {
		t.Errorf("shells %+v", list)
	}
	// Print shows text in the project's own shell only.
	r.Print("p2", info.ID, "not-mine\r\n")
	r.Print("p1", info.ID, "printed-note\r\n")
	if got := bytes.Join(readUntil(t, out, regexp.MustCompile("printed-note")), nil); bytes.Contains(got, []byte("not-mine")) {
		t.Error("another project printed in the shell")
	}

	r.Close("p2", info.ID)
	if _, err := m.Get(info.ID); err != nil {
		t.Fatal("another project's run closed the shell")
	}
	session, err := m.Start(Spec{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	r.Close("p1", session.ID())
	r.Close("p1", info.ID)
	waitDone(t, tm)
	select {
	case <-session.Done():
		t.Error("a run closed a terminal that is not one of the project's shells")
	default:
	}
}

// A run configuration's environment reaches the shell its command runs in.
func TestRunnerSetsTheConfigurationsEnvironment(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	command := "echo got-${FLOCK_RUN_MODE}x"
	if runtime.GOOS == "windows" {
		command = "Write-Output ('got-' + $env:FLOCK_RUN_MODE + 'x')"
	}
	runShell(t, Runner{M: m}, "Env", command, []string{"FLOCK_RUN_MODE=dev"}, regexp.MustCompile("got-devx"))
}

// shellTries is how many times runShell starts a shell that ends before it
// prints anything of its own.
const shellTries = 3

// runShell runs command in a new project shell and reads its output until
// want, returning the shell and its reader. A shell that ends before it has
// printed anything past the console's own setup did not start: Windows ends a
// console program that cannot be given a console, which a busy machine does
// now and then, and nothing the runner does comes into it. That shell is
// started again, with its exit code logged. Any other end fails the test.
func runShell(t *testing.T, r Runner, title, command string, env []string, want *regexp.Regexp) (proto.Terminal, *Term, *Reader) {
	t.Helper()
	var codes []string
	for range shellTries {
		info, err := r.Run("p1", t.TempDir(), title, command, env, 80, 24)
		if err != nil {
			t.Fatal(err)
		}
		tm, err := r.M.Get(info.ID)
		if err != nil {
			t.Fatal(err)
		}
		out := attach(tm)
		got, err := readFor(out, want)
		if err == nil {
			return info, tm, out
		}
		<-tm.Done()
		code := fmt.Sprintf("%#x", uint32(tm.ExitCode()))
		if !errors.Is(err, io.EOF) || printed(got) {
			t.Fatalf("%v waiting for %s, exit code %s, in %q", err, want, code, got)
		}
		t.Logf("the shell ended before it printed anything, exit code %s; starting another", code)
		codes = append(codes, code)
	}
	t.Fatalf("%d shells ended before they printed anything, exit codes %v", shellTries, codes)
	return proto.Terminal{}, nil, nil
}

// readFor reads until want, returning what was read and the reader's error.
func readFor(r *Reader, want *regexp.Regexp) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var all []byte
	for {
		p, err := r.Next(ctx)
		all = append(all, p...)
		if want.Match(all) {
			return all, nil
		}
		if err != nil {
			return all, err
		}
	}
}

// consoleSetup is what the console prints before the shell does anything:
// modes, clearing, cursor moves, blank lines and the window title.
var consoleSetup = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]|\x1b\][^\a]*\a|[\r\n ]`)

// printed reports whether output holds anything past the console's setup.
func printed(output []byte) bool {
	return len(consoleSetup.ReplaceAll(output, nil)) > 0
}

func TestOnlyTheConsolesSetupIsNotPrinted(t *testing.T) {
	// What a Windows runner's shell showed before it ended unstarted.
	setup := "\x1b[?9001h\x1b[?1004h\x1b[?25l\x1b[2J\x1b[m\x1b[H\r\n\r\n\r\n\x1b[H\x1b]0;C:\\Program Files\\PowerShell\\7\\pwsh.exe\a\x1b[?25h"
	if printed([]byte(setup)) {
		t.Error("the console's setup counted as the shell's output")
	}
	if !printed([]byte(setup + "PS C:\\> ")) {
		t.Error("a prompt did not count")
	}
}
