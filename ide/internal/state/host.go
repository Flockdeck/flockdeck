package state

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/internal/store"
)

// ErrHostRunning is LockHost's answer while another host holds the lock.
var ErrHostRunning = errors.New("Flockdeck is already running for this user")

// HostInfo is host.json: where the running host listens and its token.
type HostInfo struct {
	Addr  string `json:"addr"`
	Port  int    `json:"port"`
	Token string `json:"token"`
	// PID is the host's process, which a window may end when the host has
	// stopped answering and the person asks it to.
	PID int `json:"pid,omitempty"`
}

// LockHost takes host.lock in dir, so that only one host writes the state
// files. The system lets the lock go if the process dies holding it. release
// removes host.json and then lets go.
func LockHost(dir string) (release func(), err error) {
	unlock, err := store.LockWait(filepath.Join(dir, "host.lock"), 0)
	if errors.Is(err, store.ErrLockTimeout) {
		return nil, ErrHostRunning
	}
	if err != nil {
		return nil, err
	}
	// One left by a host that crashed names nothing.
	os.Remove(hostFile(dir))
	return func() {
		os.Remove(hostFile(dir))
		unlock()
	}, nil
}

func hostFile(dir string) string { return filepath.Join(dir, "host.json") }

// HostHeld reports whether a host holds host.lock in dir now. It takes the
// lock for a moment when none does, so it is asked only of a host that has
// stopped answering, never while one may be starting.
func HostHeld(dir string) bool {
	unlock, err := store.LockWait(filepath.Join(dir, "host.lock"), 0)
	if err != nil {
		return errors.Is(err, store.ErrLockTimeout)
	}
	unlock()
	return false
}

// LiveSessions counts the sessions sessions.json in dir says had a process
// when it was last written, which a host started again resumes. The file is
// the claude package's; only its live mark is read here.
func LiveSessions(dir string) (int, error) {
	var list []struct {
		Live bool `json:"live"`
	}
	if _, err := statefile.Load(filepath.Join(dir, "sessions.json"), &list); err != nil {
		return 0, err
	}
	n := 0
	for _, s := range list {
		if s.Live {
			n++
		}
	}
	return n, nil
}

// WriteHost records the running host. Only the holder of the lock calls it.
func WriteHost(dir string, info HostInfo) error {
	data, err := json.Marshal(info)
	if err != nil {
		return err
	}
	return store.WriteAtomic(hostFile(dir), data)
}

// ReadHost reads host.json.
func ReadHost(dir string) (HostInfo, error) {
	var info HostInfo
	data, err := os.ReadFile(hostFile(dir))
	if err != nil {
		return info, err
	}
	err = json.Unmarshal(data, &info)
	return info, err
}
