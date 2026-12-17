package claude

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/procstat"
)

// fakeProcesses is a process tree the test sets, read through ProcessSampler.
type fakeProcesses struct {
	mu    sync.Mutex
	tree  map[int]procstat.Metric // nil reads as a tree that could not be read
	reads int
}

func (p *fakeProcesses) Trees(roots []int) map[int]map[int]procstat.Metric {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reads++
	out := map[int]map[int]procstat.Metric{}
	for _, root := range roots {
		if p.tree != nil {
			out[root] = cloneTree(p.tree)
		}
	}
	return out
}

func cloneTree(t map[int]procstat.Metric) map[int]procstat.Metric {
	c := make(map[int]procstat.Metric, len(t))
	for k, v := range t {
		c[k] = v
	}
	return c
}

// use adds CPU time to one process of the tree.
func (p *fakeProcesses) use(pid int, d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := p.tree[pid]
	m.CPU += d
	p.tree[pid] = m
}

// stuckFixture is a session working since the fake clock's start, with a
// process tree of claude and one child, and a clock the test moves.
type stuckFixture struct {
	*fixture
	now   time.Time
	procs *fakeProcesses
	id    string
}

func newStuck(t *testing.T) *stuckFixture {
	f := &stuckFixture{fixture: newFixture(t), now: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)}
	f.procs = &fakeProcesses{tree: map[int]procstat.Metric{
		100: {CPU: time.Second, Started: 1},
		101: {CPU: time.Second, Started: 2},
	}}
	f.mu.Lock()
	f.clock = func() time.Time { return f.now }
	f.processes = f.procs
	f.mu.Unlock()
	s := f.start(t, proto.SessionStartParams{Name: "long turn"})
	f.id = s.ID
	f.Apply(s.ID, s.LaunchID, Event{Name: "UserPromptSubmit"})
	if got := f.get(t, s.ID).State; got != proto.StateWorking {
		t.Fatalf("session is %s", got)
	}
	return f
}

// pass moves the clock on by d in steps of stuckCheck, checking at each.
func (f *stuckFixture) pass(d time.Duration) {
	for end := f.now.Add(d); f.now.Before(end); {
		f.mu.Lock()
		f.now = f.now.Add(stuckCheck)
		f.mu.Unlock()
		f.checkStuck()
	}
}

func (f *stuckFixture) session(t *testing.T) proto.Session { return f.get(t, f.id) }

// output is a chunk of the session's terminal output arriving.
func (f *stuckFixture) output(t *testing.T) {
	t.Helper()
	f.mu.Lock()
	s, err := f.find(f.id)
	f.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	f.sawOutput(s, s.LaunchID)
}

// A working session quiet on its terminal and hooks, whose processes use no
// CPU, is marked after stuckQuiet and stuckIdleFor, and not before. Its
// processes are not read until it has been quiet for stuckQuiet. The mark
// stands, and after stuckTell says so for a phone to be told.
func TestAQuietIdleSessionIsMarkedAsMaybeStuck(t *testing.T) {
	f := newStuck(t)
	f.pass(stuckQuiet - stuckCheck)
	if f.procs.reads != 0 {
		t.Fatalf("read the processes %d times before the session was quiet for long", f.procs.reads)
	}
	f.pass(stuckIdleFor)
	if got := f.session(t); got.StuckSince != "" {
		t.Fatalf("marked after %s: %+v", stuckQuiet+stuckIdleFor-stuckCheck, got.StuckSince)
	}
	f.pass(stuckCheck)
	got := f.session(t)
	if got.StuckSince == "" || got.StuckLong {
		t.Fatalf("after %s quiet and idle, stuck since %q, long %v", stuckQuiet+stuckIdleFor, got.StuckSince, got.StuckLong)
	}
	if got.State != proto.StateWorking || len(f.terms.started) != 1 {
		t.Fatalf("the host acted on the mark: %s, %d launches", got.State, len(f.terms.started))
	}
	f.pass(stuckTell - stuckCheck)
	if f.session(t).StuckLong {
		t.Fatal("long before stuckTell")
	}
	f.pass(stuckCheck)
	if !f.session(t).StuckLong {
		t.Fatal("not long after stuckTell")
	}
}

// What a long build or a long think looks like is never marked: processes
// that use CPU, processes that start and end, and a terminal that keeps
// drawing.
func TestABusySessionIsNeverMarked(t *testing.T) {
	for name, busy := range map[string]func(f *stuckFixture, t *testing.T){
		"a build using CPU": func(f *stuckFixture, _ *testing.T) { f.procs.use(101, 5*time.Second) },
		"a build starting processes": func(f *stuckFixture, _ *testing.T) {
			f.procs.mu.Lock()
			f.procs.tree[200+len(f.procs.tree)] = procstat.Metric{Started: uint64(len(f.procs.tree) + 10)}
			f.procs.mu.Unlock()
		},
		"a spinner drawing": func(f *stuckFixture, t *testing.T) { f.output(t) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newStuck(t)
			for range 40 {
				f.pass(time.Minute)
				busy(f, t)
			}
			if got := f.session(t); got.StuckSince != "" {
				t.Fatalf("marked after 40 busy minutes: %q", got.StuckSince)
			}
		})
	}
}

// An idle Node.js process spends a little CPU on its timers, which is not
// work: under stuckCPU of a core, the session is still marked.
func TestATrickleOfCPUIsIdle(t *testing.T) {
	f := newStuck(t)
	for range 20 {
		f.pass(stuckCheck)
		f.procs.use(100, 100*time.Millisecond) // a third of one percent
	}
	if f.session(t).StuckSince == "" {
		t.Fatal("not marked with a trickle of CPU")
	}
}

// A session whose processes cannot be read is never marked: CPU decides.
func TestASessionWhoseProcessesCannotBeReadIsNotMarked(t *testing.T) {
	f := newStuck(t)
	f.procs.tree = nil
	f.pass(30 * time.Minute)
	if got := f.session(t); got.StuckSince != "" {
		t.Fatalf("marked with nothing read: %q", got.StuckSince)
	}
}

// The mark goes as soon as anything happens, and the watch starts over:
// output, a hook event, CPU used, or the turn ending.
func TestTheMarkGoesAtTheFirstSignOfLife(t *testing.T) {
	for name, sign := range map[string]func(f *stuckFixture, t *testing.T){
		"output": func(f *stuckFixture, t *testing.T) { f.output(t) },
		"a hook": func(f *stuckFixture, _ *testing.T) {
			f.Apply(f.id, f.session(t).LaunchID, Event{Name: "PreToolUse", ToolName: "Bash"})
		},
		"CPU":        func(f *stuckFixture, _ *testing.T) { f.procs.use(100, 10*time.Second); f.pass(stuckCheck) },
		"a turn end": func(f *stuckFixture, _ *testing.T) { f.Apply(f.id, f.session(t).LaunchID, Event{Name: "Stop"}) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newStuck(t)
			f.pass(stuckQuiet + stuckIdleFor + stuckTell)
			if got := f.session(t); got.StuckSince == "" || !got.StuckLong {
				t.Fatalf("not marked: %+v", got)
			}
			sign(f, t)
			if got := f.session(t); got.StuckSince != "" || got.StuckLong {
				t.Fatalf("still marked after %s: %q", name, got.StuckSince)
			}
			// The watch starts over: not marked again within stuckIdleFor,
			// the least it takes after CPU, when the terminal is still quiet.
			f.pass(stuckIdleFor - stuckCheck)
			if got := f.session(t); got.StuckSince != "" {
				t.Fatalf("marked again %s after %s", stuckIdleFor-stuckCheck, name)
			}
		})
	}
}

// A computer that sleeps does not mark its sessions on waking, nor have a
// phone told of one marked before: Windows counts the sleep between two
// checks, and nothing ran in it. The quiet before the sleep still counts.
func TestSleepDoesNotMarkASessionStuck(t *testing.T) {
	f := newStuck(t)
	f.pass(stuckQuiet + stuckCheck) // quiet, and its processes watched
	f.mu.Lock()
	f.now = f.now.Add(8 * time.Hour)
	f.mu.Unlock()
	f.checkStuck()
	if got := f.session(t); got.StuckSince != "" {
		t.Fatalf("marked on waking: %q", got.StuckSince)
	}
	f.pass(stuckIdleFor)
	if f.session(t).StuckSince == "" {
		t.Fatal("not marked once it stayed idle after waking")
	}
	f.pass(stuckCheck)
	if f.session(t).StuckLong {
		t.Fatal("long at once")
	}
	f.mu.Lock()
	f.now = f.now.Add(8 * time.Hour)
	f.mu.Unlock()
	f.checkStuck()
	if f.session(t).StuckLong {
		t.Fatal("a phone was told on waking of a session marked a moment before the sleep")
	}
}

// The check woke every 30 s with no session working, when there is nothing
// to look at. It now takes its ticks only while one works, and an idle spell
// is not counted as sleep once one works again.
func TestTheStuckCheckSleepsWhileNoSessionWorks(t *testing.T) {
	f := newStuck(t)
	f.Apply(f.id, f.session(t).LaunchID, Event{Name: "Stop"})
	ticks := make(chan time.Time)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); f.watchStuck(ctx, ticks) }()
	defer func() { cancel(); <-done }()
	taken := func() bool {
		select {
		case ticks <- time.Time{}:
			return true
		case <-time.After(100 * time.Millisecond):
			return false
		}
	}
	if taken() {
		t.Fatal("a tick was taken with no session working")
	}
	f.mu.Lock()
	checked := f.stuckChecked
	f.mu.Unlock()
	if !checked.IsZero() {
		t.Fatalf("the last check, at %s, stays for skipSleep over the idle spell", checked)
	}
	f.Apply(f.id, f.session(t).LaunchID, Event{Name: "UserPromptSubmit"})
	if !taken() || !taken() {
		t.Fatal("the ticks were not taken with a session working")
	}
}
