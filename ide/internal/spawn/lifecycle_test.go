package spawn

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// pending waits for the one question open, and returns its id.
func pending(t *testing.T, team *Team) string {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if p := team.Tree().Pending; len(p) == 1 {
			return p[0].ID
		}
	}
	t.Fatal("nothing was asked")
	return ""
}

// A yes from the phone for a manager that has ended is refused, so whoever
// answered hears that no helper starts; and a manager that ends as the yes
// arrives, before its request is cancelled, gets no helper either.
func TestAYesForAManagerThatEndedStartsNothing(t *testing.T) {
	team, f := newTeam(t, t.TempDir(), false)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := team.Spawn(ctx, lead, SpawnArgs{Task: "x"})
		done <- err
	}()
	id := pending(t, team)
	f.end(lead.ID)
	var refused *proto.Error
	if err := team.Approve(id, true); !errors.As(err, &refused) || refused.Code != proto.CodeConflict {
		t.Fatalf("a yes for an ended manager: %v", err)
	}
	cancel() // its request ends with it
	if err := <-done; err == nil || len(f.started) != 0 {
		t.Fatalf("started %v: %v", f.started, err)
	}

	team, f = newTeam(t, t.TempDir(), false)
	f.endOnAnswer = true
	go func() {
		_, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "x"})
		done <- err
	}()
	if err := team.Approve(pending(t, team), true); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, errParentGone) || len(f.started) != 0 {
		t.Fatalf("started %v: %v", f.started, err)
	}
}

// A helper's answer is kept as it stops, before git is asked what it
// changed: a host that stops in between stores it when it starts again, and
// the manager gets it.
func TestAnAnswerAHostStoppedOnIsStoredWhenItStarts(t *testing.T) {
	dir := t.TempDir()
	team, _ := newTeam(t, dir, true)
	id := start(t, team, "x")
	hold := make(chan struct{})
	// Let the first host's held store finish before t.TempDir removes the
	// folder it writes to: cleanups run last-registered first.
	t.Cleanup(func() { close(hold); team.bg.Wait() })
	team.checkout.(*fakeCheckout).hold = hold
	team.Event(proto.Session{ID: id, Name: "helper", State: proto.StateFinished}, "the answer")

	again, _ := newTeam(t, dir, true, proto.Session{ID: id, ParentID: lead.ID, State: proto.StateExited})
	again.bg.Wait()
	got, err := again.Wait(context.Background(), lead.ID, nil, time.Second)
	if err != nil || !strings.Contains(got, "final answer:\nthe answer") {
		t.Fatalf("the manager was told %q: %v", got, err)
	}
}

// A helper whose folder was deleted under it is reported with its answer,
// and with why what it changed is not listed.
func TestAHelperWhoseFolderWentIsReportedSo(t *testing.T) {
	team, _ := newTeam(t, t.TempDir(), true)
	id := start(t, team, "x")
	gone := filepath.Join(t.TempDir(), "deleted")
	team.mu.Lock()
	team.children[id].Checkout = gone
	team.mu.Unlock()
	team.checkout.(*fakeCheckout).err = errors.New("not a git repository")
	finish(team, id, "done")
	got, err := team.Wait(context.Background(), lead.ID, nil, time.Second)
	if err != nil || !strings.Contains(got, "final answer:\ndone") || !strings.Contains(got, "its folder "+gone+" is gone") {
		t.Fatalf("the manager was told %q: %v", got, err)
	}
}

// A helper idle with no answer once it began, whose turn the user
// interrupted or a restart cut short, is reported to its manager's wait, not
// waited for until the time runs out; one not started on its task yet is
// still waited for.
func TestAHelperStoppedPartWayIsReported(t *testing.T) {
	idle := func(id string) proto.Session {
		return proto.Session{ID: id, ParentID: lead.ID, Name: "helper", State: proto.StateIdle, PID: 1}
	}
	dir := t.TempDir()
	team, _ := newTeam(t, dir, true)
	id := start(t, team, "x")
	team.Event(idle(id), "")
	if got, _ := team.Wait(context.Background(), lead.ID, nil, 50*time.Millisecond); !strings.Contains(got, "Time ran out") {
		t.Fatalf("a helper not started on its task: %q", got)
	}
	team.Event(proto.Session{ID: id, Name: "helper", State: proto.StateWorking}, "")
	team.Event(idle(id), "")
	got, err := team.Wait(context.Background(), lead.ID, nil, time.Minute)
	if err != nil || !strings.Contains(got, "stopped part way through its turn") {
		t.Fatalf("an interrupted helper: %q %v", got, err)
	}

	// The host restarts: the helper comes back idle, its turn cut short.
	again, _ := newTeam(t, dir, true, idle(id))
	again.Event(idle(id), "")
	got, err = again.Wait(context.Background(), lead.ID, nil, time.Minute)
	if err != nil || !strings.Contains(got, "stopped part way through its turn") {
		t.Fatalf("a helper cut short by a restart: %q %v", got, err)
	}
}

// A helper that finished and was ended while its answer was being stored was
// reported as exited with no answer to a wait for it, and a wait for every
// helper said none was running: the lead took it to have failed, and the
// answer came after. Either wait now has its answer.
func TestAHelperEndedAsItsAnswerIsStoredIsWaitedForWithIt(t *testing.T) {
	for _, named := range []bool{true, false} {
		team, sessions := newTeam(t, t.TempDir(), true)
		id := start(t, team, "x")
		hold := make(chan struct{})
		team.checkout.(*fakeCheckout).hold = hold
		team.Event(proto.Session{ID: id, Name: "helper", State: proto.StateFinished}, "the answer")
		sessions.end(id)
		var ids []string // none: every helper with something to wait for
		if named {
			ids = []string{id}
		}
		got := make(chan string, 1)
		go func() {
			s, _ := team.Wait(context.Background(), lead.ID, ids, 10*time.Second)
			got <- s
		}()
		select {
		case s := <-got:
			close(hold)
			team.bg.Wait()
			t.Fatalf("waiting for %v returned before the answer was stored: %q", ids, s)
		case <-time.After(300 * time.Millisecond):
		}
		close(hold)
		if s := <-got; !strings.Contains(s, "final answer:\nthe answer") {
			t.Fatalf("waiting for %v, the manager was told %q", ids, s)
		}
		team.bg.Wait()
	}
}

// In a project that starts helpers unasked, a lead that ended before its
// spawn got through had its helper started all the same, with no one to
// answer to. It is refused as one asked about is.
func TestAnUnaskedSpawnOfALeadThatEndedIsRefused(t *testing.T) {
	team, f := newTeam(t, t.TempDir(), true)
	f.end(lead.ID)
	if _, err := team.Spawn(context.Background(), lead, SpawnArgs{Task: "x"}); !errors.Is(err, errParentGone) || len(f.started) != 0 {
		t.Fatalf("started %v: %v", f.started, err)
	}
}
