package claude

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// lowMemory always asks, and keeps the processes it was told were running.
type lowMemory struct{ running [][]int }

func (l *lowMemory) BeforeStart(running []int) error {
	l.running = append(l.running, running)
	return api.Errorf(proto.CodeLowMemory, "This computer has 1.0 GB free. Each Claude Code session uses about 400 MB.")
}

func isLowMemory(err error) bool {
	var pe *proto.Error
	return errors.As(err, &pe) && pe.Code == proto.CodeLowMemory
}

// A session the user starts, opens again or forks is asked about first when
// memory is low, with the running sessions' processes to measure, and starts
// with StartAnyway. A helper is not: the session that asked for it was.
func TestAStartIsAskedAboutWhenMemoryIsLow(t *testing.T) {
	f := newFixture(t)
	first := f.start(t, proto.SessionStartParams{})
	low := &lowMemory{}
	f.o.Memory = low
	ctx := context.Background()
	if _, err := f.Start(ctx, proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}}); !isLowMemory(err) {
		t.Fatalf("not asked: %v", err)
	}
	if len(f.terms.started) != 1 || len(f.List()) != 1 {
		t.Fatalf("started though asked: %d terminals, %d sessions", len(f.terms.started), len(f.List()))
	}
	if len(low.running) != 1 || len(low.running[0]) != 1 || low.running[0][0] != first.PID {
		t.Errorf("measured %v", low.running)
	}
	if _, err := f.Start(ctx, proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, StartAnyway: true}); err != nil {
		t.Fatalf("started anyway: %v", err)
	}
	if _, err := f.StartHelper(ctx, proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}}, first.ID); err != nil {
		t.Fatalf("a helper was asked about: %v", err)
	}

	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "aaaa.jsonl"), []byte(`{"type":"user","message":{"content":"Add a retry button"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, fork := range []bool{false, true} {
		p := proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa", Fork: fork}
		if _, err := f.Resume(ctx, p); !isLowMemory(err) {
			t.Errorf("fork %v: not asked: %v", fork, err)
		}
	}
	started := len(f.terms.started)
	if _, err := f.Resume(ctx, proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa", StartAnyway: true}); err != nil || len(f.terms.started) != started+1 {
		t.Fatalf("opened anyway: %v", err)
	}
	// Opening a conversation that is running starts nothing, so asks nothing.
	if _, err := f.Resume(ctx, proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa"}); err != nil {
		t.Errorf("asked about a session already running: %v", err)
	}
}

// The sessions running when the host stopped, for an update say, start again
// with the next host however little memory is free: nobody is there to ask,
// and each was running a moment before.
func TestSessionsStartAgainAfterARestartWhenMemoryIsLow(t *testing.T) {
	f := newFixture(t)
	lead := f.start(t, proto.SessionStartParams{Name: "lead"})
	helper, err := f.StartHelper(context.Background(), proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, Name: "helper"}, lead.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.Stop()
	for _, term := range f.terms.started {
		term.Close()
	}
	low := &lowMemory{}
	f.o.Memory = low
	again, terms := f.reopen(t)
	again.StartAgain(context.Background())
	if got := startedIDs(terms); !slices.Equal(got, []string{lead.ID, helper.ID}) {
		t.Fatalf("started %v again, want %v", got, []string{lead.ID, helper.ID})
	}
	if len(low.running) != 0 {
		t.Errorf("asked about memory %d times", len(low.running))
	}
}

// A move starts Claude Code again, so it is asked about too when memory is
// low, leaves the session where it was, and moves with StartAnyway.
func TestAMoveIsAskedAboutWhenMemoryIsLow(t *testing.T) {
	f := newFixture(t)
	f.o.Providers, f.o.Limits = &fakeProviders{}, &fakeLimits{}
	s := f.start(t, proto.SessionStartParams{})
	f.o.Memory = &lowMemory{}
	ctx := context.Background()
	if _, err := f.MoveTo(ctx, proto.SessionMoveParams{ID: s.ID, Provider: "local"}); !isLowMemory(err) {
		t.Fatalf("not asked: %v", err)
	}
	if got := f.get(t, s.ID); got.Provider == "local" || len(f.terms.started) != 1 {
		t.Fatalf("moved though asked: %+v, %d terminals", got, len(f.terms.started))
	}
	moved, err := f.MoveTo(ctx, proto.SessionMoveParams{ID: s.ID, Provider: "local", StartAnyway: true})
	if err != nil || moved.Provider != "local" {
		t.Fatalf("moved anyway: %+v, %v", moved, err)
	}
}
