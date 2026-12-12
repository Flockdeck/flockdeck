package testrun

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Each ended run goes first in its project's history, with when it started,
// how long it took, the tests that failed and the slowest; the history keeps
// the newest MaxTestHistory.
func TestEndedRunsAreKeptInTheHistory(t *testing.T) {
	f := newFixture(t, &fakeGo{stream: stream})
	clock := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	f.r.now = func() time.Time { clock = clock.Add(1500 * time.Millisecond); return clock }
	for range proto.MaxTestHistory + 1 {
		if _, err := f.r.Start(context.Background(), proto.TestStartParams{ID: "r1", Command: "go test -v ./... -run Old -args -flag"}); err != nil {
			t.Fatal(err)
		}
		f.until(t, proto.TestDone)
	}
	h := f.r.History("")
	if len(h.Runs) != proto.MaxTestHistory {
		t.Fatalf("kept %d runs", len(h.Runs))
	}
	e := h.Runs[0]
	if e.Summary.Title != "unit" || e.Config != "r1" || e.Elapsed != 1500 || e.Summary.Counts != (proto.TestCounts{Passed: 1, Failed: 2, Skipped: 1}) {
		t.Errorf("entry %+v", e)
	}
	if e.Started != "2026-12-12T10:01:01Z" || h.Runs[1].Started != "2026-12-12T10:00:58Z" {
		t.Errorf("started %s, then %s", e.Started, h.Runs[1].Started)
	}
	if want := []proto.TestRef{{Package: "example.com/m/a", Test: "TestTable"}, {Package: "example.com/m/a", Test: "TestTable/empty"}}; !reflect.DeepEqual(e.Failed, want) {
		t.Errorf("failed %+v", e.Failed)
	}
	if want := []proto.TestRef{{Package: "example.com/m/a", Test: "TestOK", Elapsed: 250}, {Package: "example.com/m/a", Test: "TestTable", Elapsed: 10}}; !reflect.DeepEqual(e.Slowest, want) {
		t.Errorf("slowest %+v", e.Slowest)
	}
	if other := f.r.History("elsewhere"); len(other.Runs) != 0 {
		t.Errorf("another project's history %+v", other)
	}
}
