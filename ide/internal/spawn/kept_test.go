package spawn

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/proto"
)

// A result that cannot be read is moved aside, for the host's notice to name,
// and the others are kept.
func TestADamagedResultIsMovedAside(t *testing.T) {
	dir := t.TempDir()
	results := filepath.Join(dir, "results")
	if err := os.MkdirAll(results, 0o700); err != nil {
		t.Fatal(err)
	}
	good, _ := json.Marshal(record{Result: proto.Result{SessionID: "good"}, ParentID: lead.ID})
	for name, data := range map[string]string{"good.json": string(good), "cut.json": `{"sessionId":"cu`} {
		if err := os.WriteFile(filepath.Join(results, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	team, _ := newTeam(t, dir, false)
	if _, ok := team.children["good"]; !ok {
		t.Error("the good result was not kept")
	}
	if _, err := os.Stat(filepath.Join(results, "cut.json")); !os.IsNotExist(err) {
		t.Errorf("the damaged result is still in place: %v", err)
	}
	aside, err := statefile.Damaged(dir)
	if err != nil || len(aside) != 1 || statefile.Original(aside[0]) != filepath.Join(results, "cut.json") {
		t.Errorf("set aside: %v, %v", aside, err)
	}
}

// A result the disk would not take is written once it will, with no change
// to make it, so a helper's answer is not lost at the next start.
func TestAResultNotSavedIsSavedOnceTheDiskTakesIt(t *testing.T) {
	dir := t.TempDir()
	team, _ := newTeam(t, dir, false)
	team.retryEvery = 20 * time.Millisecond
	path := filepath.Join(dir, "results", "helper.json")
	// A folder where the file goes refuses the write.
	if err := os.MkdirAll(filepath.Join(path, "in the way"), 0o700); err != nil {
		t.Fatal(err)
	}
	team.mu.Lock()
	c := &child{record: record{Result: proto.Result{SessionID: "helper", FinalMessage: "the answer"}, ParentID: lead.ID}}
	team.children["helper"] = c
	team.save(c)
	team.mu.Unlock()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(data), "the answer") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the result was not saved again: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	team.mu.Lock()
	defer team.mu.Unlock()
	if len(team.unsaved) != 0 || team.retry != nil {
		t.Errorf("still to save: %v, retry %v", team.unsaved, team.retry != nil)
	}
}
