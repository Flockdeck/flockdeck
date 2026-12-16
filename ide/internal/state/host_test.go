package state

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOneHostAtATime(t *testing.T) {
	dir := t.TempDir()
	release, err := LockHost(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := HostInfo{Addr: "127.0.0.1:1234", Port: 1234, Token: "secret"}
	if err := WriteHost(dir, want); err != nil {
		t.Fatal(err)
	}
	if other, err := LockHost(dir); !errors.Is(err, ErrHostRunning) {
		if other != nil {
			other()
		}
		t.Fatalf("a second host got the lock: %v", err)
	}
	// The refused host leaves the running one's record alone.
	if got, err := ReadHost(dir); err != nil || got != want {
		t.Fatalf("host.json = %+v, %v", got, err)
	}
	release()
	if _, err := ReadHost(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("host.json outlived its host: %v", err)
	}
	again, err := LockHost(dir)
	if err != nil {
		t.Fatalf("the lock was not let go: %v", err)
	}
	again()
}

// HostHeld sees a host that holds the lock, and leaves the lock free when
// none does.
func TestHostHeldSeesTheLockHolder(t *testing.T) {
	dir := t.TempDir()
	if HostHeld(dir) {
		t.Fatal("held with no host")
	}
	release, err := LockHost(dir)
	if err != nil {
		t.Fatalf("HostHeld left the lock taken: %v", err)
	}
	if !HostHeld(dir) {
		t.Error("not held while a host holds it")
	}
	release()
	if HostHeld(dir) {
		t.Error("held once the host let go")
	}
}

// LiveSessions counts the sessions marked live, none for no file.
func TestLiveSessionsCountsThoseWithAProcess(t *testing.T) {
	dir := t.TempDir()
	if n, err := LiveSessions(dir); n != 0 || err != nil {
		t.Fatalf("no file: %d, %v", n, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sessions.json"), []byte(`[{"id":"a","live":true},{"id":"b"},{"id":"c","live":true}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := LiveSessions(dir); n != 2 || err != nil {
		t.Fatalf("got %d, %v", n, err)
	}
}
