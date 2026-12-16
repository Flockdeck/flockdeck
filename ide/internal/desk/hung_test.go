package desk

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/state"
)

// hungRig is a state directory whose host lock this test holds, as a hung
// host would, with host.json naming a process that does not exist. Program
// lookup and kill are fakes: the kill lets go of the lock, as the end of the
// real process would. No real process is ever ended.
type hungRig struct {
	dir      string
	release  func()
	programs map[int]string
	killed   []int
}

const hungPID = 987654

func newHungRig(t *testing.T) *hungRig {
	t.Helper()
	r := &hungRig{dir: t.TempDir(), programs: map[int]string{hungPID: filepath.Join("installed", "Flockdeck", "flockdeck.exe")}}
	release, err := state.LockHost(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	r.release = release
	t.Cleanup(func() { r.release() })
	r.names(t, hungPID)
	if err := os.WriteFile(filepath.Join(r.dir, "sessions.json"), []byte(`[{"id":"a","live":true},{"id":"b","live":true},{"id":"c"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	oldProgram, oldKill, oldWait := programOf, kill, endWait
	t.Cleanup(func() { programOf, kill, endWait = oldProgram, oldKill, oldWait })
	programOf = func(pid int) (string, error) {
		if p, ok := r.programs[pid]; ok {
			return p, nil
		}
		return "", errors.New("no such process")
	}
	kill = func(pid int) error {
		r.killed = append(r.killed, pid)
		r.release()
		r.release = func() {}
		return nil
	}
	return r
}

// names writes host.json naming pid, as the host holding the lock does.
func (r *hungRig) names(t *testing.T, pid int) {
	t.Helper()
	if err := state.WriteHost(r.dir, state.HostInfo{Addr: "127.0.0.1:1", Token: "t", PID: pid}); err != nil {
		t.Fatal(err)
	}
}

// A host that holds the lock and runs Flockdeck's host program is one a
// window may offer to end, with the sessions a restart would stop and resume.
func TestAHungHostIsFoundWithItsSessions(t *testing.T) {
	r := newHungRig(t)
	if h, ok := HungHost(r.dir); !ok || h != (Hung{PID: hungPID, Live: 2}) {
		t.Fatalf("HungHost = %+v, %t", h, ok)
	}
}

// Nothing is offered for a process that is not a Flockdeck host, one
// host.json does not name, this process, or when no host holds the lock.
func TestOnlyAFlockdeckHostHoldingTheLockIsOffered(t *testing.T) {
	cases := map[string]func(*testing.T, *hungRig){
		"another program": func(_ *testing.T, r *hungRig) { r.programs[hungPID] = filepath.Join("bin", "notepad.exe") },
		"a name like it":  func(_ *testing.T, r *hungRig) { r.programs[hungPID] = filepath.Join("bin", "flockdeck-app.exe") },
		"no process":      func(_ *testing.T, r *hungRig) { delete(r.programs, hungPID) },
		"no pid":          func(t *testing.T, r *hungRig) { r.names(t, 0) },
		"this process": func(t *testing.T, r *hungRig) {
			r.names(t, os.Getpid())
			r.programs[os.Getpid()] = "flockdeck.exe"
		},
		"no lock held": func(t *testing.T, r *hungRig) {
			r.release()
			r.release = func() {}
			// A host that crashed holding it leaves host.json naming it.
			r.names(t, hungPID)
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			r := newHungRig(t)
			change(t, r)
			if h, ok := HungHost(r.dir); ok {
				t.Fatalf("offered %+v", h)
			}
		})
	}
}

// EndHost ends the process named, and returns once the lock is free.
func TestEndHostEndsTheHungHost(t *testing.T) {
	r := newHungRig(t)
	h, _ := HungHost(r.dir)
	if err := EndHost(r.dir, h); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.killed, []int{hungPID}) || state.HostHeld(r.dir) {
		t.Fatalf("killed %v, held %t", r.killed, state.HostHeld(r.dir))
	}
}

// A host that is no longer the one seen hung, as another took its place
// while the person read the question, is not ended.
func TestEndHostLeavesAHostThatChanged(t *testing.T) {
	r := newHungRig(t)
	h, _ := HungHost(r.dir)
	r.programs[hungPID+1] = "flockdeck"
	r.names(t, hungPID+1)
	if err := EndHost(r.dir, h); !errors.Is(err, ErrNotHung) || len(r.killed) != 0 {
		t.Fatalf("err %v, killed %v", err, r.killed)
	}
}

// A process that does not end is said, not waited on for ever.
func TestEndHostSaysAHostThatDidNotEnd(t *testing.T) {
	r := newHungRig(t)
	endWait = 300 * time.Millisecond
	kill = func(pid int) error { r.killed = append(r.killed, pid); return nil }
	h, _ := HungHost(r.dir)
	if err := EndHost(r.dir, h); err == nil || !strings.Contains(err.Error(), "did not end") {
		t.Fatalf("err %v", err)
	}
}

// The real lookup names this test's own program.
func TestProcessProgramNamesThisProcess(t *testing.T) {
	self := os.Args[0]
	got, err := processProgram(os.Getpid())
	if err != nil || !strings.EqualFold(filepath.Base(got), filepath.Base(self)) {
		t.Fatalf("processProgram = %q, %v; want %s", got, err, self)
	}
}
