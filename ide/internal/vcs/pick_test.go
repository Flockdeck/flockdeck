package vcs

import (
	"strconv"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Staging, unstaging or reverting a whole big change set, tens of thousands
// of files, takes as long as reading them, not that squared: each path is
// found once.
func TestPickingManyChangesIsNotQuadratic(t *testing.T) {
	t.Parallel()
	const n = 40000
	changes := make([]proto.Change, 0, n+1)
	paths := make([]string, 0, n+2)
	for i := range n {
		p := "src/f" + strconv.Itoa(i) + ".go"
		changes = append(changes, proto.Change{Path: p})
		paths = append(paths, p)
	}
	changes = append(changes, proto.Change{Path: "new.go", From: "old.go"})
	paths = append(paths, "old.go", "new.go")
	start := time.Now()
	got, err := pick(changes, paths)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("picking %d changes took %v", n, took)
	}
	// The old name of a chosen rename comes with that change, once.
	if len(got) != n+1 || got[n].Path != "new.go" {
		t.Fatalf("picked %d, last %+v", len(got), got[len(got)-1])
	}
	if _, err := pick(changes, []string{"gone.go"}); err == nil {
		t.Error("a path with no change was picked")
	}
}
