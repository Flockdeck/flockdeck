package state

import (
	"errors"
	"os"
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
