package term

import (
	"bytes"
	"regexp"
	"runtime"
	"testing"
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
	info, err := r.Run("p1", t.TempDir(), "Tests", command, nil, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if info.Title != "Tests" {
		t.Errorf("title %q", info.Title)
	}
	if list := m.Shells("p1"); len(list) != 1 || list[0].ID != info.ID {
		t.Errorf("shells %+v", list)
	}
	tm, err := m.Get(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	out := attach(tm)
	readUntil(t, out, regexp.MustCompile("got-42"))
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
	info, err := Runner{M: m}.Run("p1", t.TempDir(), "Env", command, []string{"FLOCK_RUN_MODE=dev"}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	tm, err := m.Get(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, attach(tm), regexp.MustCompile("got-devx"))
}
