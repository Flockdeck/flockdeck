package desk

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/state"
)

// Hung is a host that holds the state directory's lock and has stopped
// answering: its process, and how many sessions restarting it would stop
// and then resume.
type Hung struct {
	PID, Live int
}

// programOf is the program a process runs, and kill ends a process; tests
// replace both, so that no test ends a real process.
var (
	programOf = processProgram
	kill      = func(pid int) error {
		p, err := os.FindProcess(pid)
		if err != nil {
			return err
		}
		return p.Kill()
	}
)

// HungHost is the host of dir when it is one a window may end: one holds the
// lock, host.json names its process, and that process runs a Flockdeck host.
// The caller has seen it not answer for a while; nothing here ends it.
func HungHost(dir string) (Hung, bool) {
	pid, ok := lockHolder(dir)
	if !ok {
		return Hung{}, false
	}
	live, _ := state.LiveSessions(dir)
	return Hung{PID: pid, Live: live}, true
}

// lockHolder is the process that holds dir's host lock, when host.json
// names one that runs a Flockdeck host. A host takes the lock before it
// writes host.json and removes the file before it lets go, so while the lock
// is held the file names the holder.
func lockHolder(dir string) (int, bool) {
	info, err := state.ReadHost(dir)
	if err != nil || info.PID <= 0 || info.PID == os.Getpid() || !state.HostHeld(dir) {
		return 0, false
	}
	program, err := programOf(info.PID)
	if err != nil || !isHostProgram(program) {
		return 0, false
	}
	return info.PID, true
}

// isHostProgram reports whether program is a Flockdeck host: flockdeck, or
// flockdeck.exe, wherever it is installed.
func isHostProgram(program string) bool {
	name := strings.ToLower(filepath.Base(program))
	return name == "flockdeck" || name == "flockdeck.exe"
}

// endWait is how long EndHost waits for an ended host to let go of the lock.
var endWait = 10 * time.Second

// EndHost ends the hung host h, once the person has asked to, after looking
// again that it is still the lock holder h named: a host that came back, or
// another that took its place, is left. It returns once the lock is free.
func EndHost(dir string, h Hung) error {
	if pid, ok := lockHolder(dir); !ok || pid != h.PID {
		return ErrNotHung
	}
	if err := kill(h.PID); err != nil {
		return fmt.Errorf("ending Flockdeck (process %d): %w", h.PID, err)
	}
	for deadline := time.Now().Add(endWait); state.HostHeld(dir); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			return fmt.Errorf("Flockdeck (process %d) did not end", h.PID)
		}
	}
	return nil
}

// ErrNotHung is EndHost's answer when the host is no longer the one to end.
var ErrNotHung = errors.New("Flockdeck is not the one that stopped answering any more, so it was left running")
