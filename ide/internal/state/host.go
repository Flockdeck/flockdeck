package state

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/jmwri/flockdeck/internal/store"
)

// ErrHostRunning is LockHost's answer while another host holds the lock.
var ErrHostRunning = errors.New("a Flockdeck host is already running for this user")

// HostInfo is host.json: where the running host listens and its token.
type HostInfo struct {
	Addr  string `json:"addr"`
	Port  int    `json:"port"`
	Token string `json:"token"`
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
