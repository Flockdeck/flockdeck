package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAHandoverIsReadOnceAndNotWhenStale(t *testing.T) {
	dir := t.TempDir()
	want := handover{Addr: "127.0.0.1:5", Token: "0123456789012345678901234567890123456789"}
	if err := writeHandover(dir, want); err != nil {
		t.Fatal(err)
	}
	if got, ok := takeHandover(dir); !ok || got != want {
		t.Fatal(got, ok)
	}
	if _, ok := takeHandover(dir); ok {
		t.Fatal("read twice")
	}
	if err := writeHandover(dir, want); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * handoverLasts)
	os.Chtimes(filepath.Join(dir, handoverFile), old, old)
	if _, ok := takeHandover(dir); ok {
		t.Fatal("a stale one was taken")
	}
}
