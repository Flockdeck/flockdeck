package claude

import (
	"context"
	"slices"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/procstat"
)

// A session that is working but shows no sign of it may be stuck: Claude
// Code's screen froze, or it waits on something that never answers. While it
// works its spinner redraws several times a second, through a long think as
// through a long build, so a working session whose terminal has been quiet
// for minutes, with no hook event either, is already unusual. CPU decides:
// one whose processes still use it, or start and end processes, is busy at
// something, however quiet. Only one that is quiet and idle on both counts
// for stuckIdleFor is marked. The host never acts on the mark; the user is
// offered End and Restart.
const (
	// stuckQuiet is how long a working session's terminal and hooks must be
	// quiet before its processes are watched.
	stuckQuiet = 5 * time.Minute
	// stuckIdleFor is how long its processes must then stay idle before it is
	// marked: seven minutes of quiet in all.
	stuckIdleFor = 2 * time.Minute
	// stuckCPU is the share of one core its processes may use between two
	// samples and still count as idle: what an idle Node.js process spends on
	// its timers, well under what any work takes.
	stuckCPU = 0.02
	// stuckCheck is how often the sessions are looked at. Processes are read
	// only for those that have been quiet for stuckQuiet.
	stuckCheck = 30 * time.Second
	// stuckTell is how long a session stays marked before a phone is told.
	stuckTell = 10 * time.Minute
)

// ProcessSampler reads process trees: for each root process id, every
// process in its tree by id, with the CPU it has used.
type ProcessSampler interface {
	Trees(roots []int) map[int]map[int]procstat.Metric
}

// procTrees reads the trees from the operating system.
type procTrees struct{}

func (procTrees) Trees(roots []int) map[int]map[int]procstat.Metric { return procstat.Trees(roots) }

// idleWatch is what the detector knows of a quiet session's processes.
type idleWatch struct {
	pid   int                     // the root it watches; a new launch starts over
	since time.Time               // when they were first seen idle
	at    time.Time               // the last sample
	procs map[int]procstat.Metric // the tree at the last sample
}

// alive records a sign of life from the session: output, a hook event or a
// change of state. It ends any watch of its processes and takes the mark away.
// The caller holds m.mu and tells the devices if it returns true.
func (s *session) alive(now time.Time) (unmarked bool) {
	s.lastSign, s.idle = now, nil
	return s.unmark()
}

// unmark takes the mark away, and says whether there was one.
func (s *session) unmark() bool {
	if s.StuckSince == "" {
		return false
	}
	s.StuckSince, s.StuckLong, s.stuckAt = "", false, time.Time{}
	return true
}

// WatchStuck looks for sessions that may be stuck until ctx ends: every
// stuckCheck while one works, and not at all while none does.
func (m *Manager) WatchStuck(ctx context.Context) {
	t := time.NewTicker(stuckCheck)
	defer t.Stop()
	m.watchStuck(ctx, t.C)
}

func (m *Manager) watchStuck(ctx context.Context, ticks <-chan time.Time) {
	for {
		if !m.anyWorking() {
			select {
			case <-ctx.Done():
				return
			case <-m.working:
			}
			continue // a mark may be left from a session that has since stopped
		}
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			m.checkStuck()
		}
	}
}

// anyWorking says whether a session works. With none, it forgets when the
// sessions were last checked: the time until one works again is not sleep
// for skipSleep to take out.
func (m *Manager) anyWorking() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.ContainsFunc(m.sessions, func(s *session) bool { return s.State == proto.StateWorking }) {
		return true
	}
	m.stuckChecked = time.Time{}
	return false
}

// checkStuck looks at each working session once: it marks one quiet and
// idle long enough, unmarks one whose processes did something, and has a
// phone told of one marked for stuckTell.
func (m *Manager) checkStuck() {
	now := m.clock()
	m.mu.Lock()
	m.skipSleep(now)
	var roots []int
	for _, s := range m.sessions {
		if m.quietWorking(s, now) {
			roots = append(roots, s.PID)
		} else {
			s.idle = nil
		}
	}
	m.mu.Unlock()
	if len(roots) == 0 {
		return
	}
	// Read with no lock held: it lists every process on the machine.
	trees := m.processes.Trees(roots)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if !m.quietWorking(s, now) {
			continue
		}
		if m.sample(s, trees[s.PID], now) {
			m.changed(s)
		}
	}
}

// skipSleep takes out of every session's quiet the time the computer slept
// since the last check, when the checks came much further apart than
// stuckCheck. Windows counts sleep in the time between two checks, and a
// session quiet before it would be marked the moment the computer woke, and
// a phone told: nothing ran while it slept, so that time says nothing. The
// caller holds m.mu.
func (m *Manager) skipSleep(now time.Time) {
	last := m.stuckChecked
	m.stuckChecked = now
	gap := now.Sub(last)
	if last.IsZero() || gap <= stuckSlept {
		return
	}
	asleep := gap - stuckCheck
	for _, s := range m.sessions {
		s.lastSign = s.lastSign.Add(asleep)
		if !s.stuckAt.IsZero() {
			s.stuckAt = s.stuckAt.Add(asleep)
		}
		if w := s.idle; w != nil {
			w.since, w.at = w.since.Add(asleep), w.at.Add(asleep)
		}
	}
}

// stuckSlept is a gap between two checks that only sleep explains: the
// ticker is late by minutes, not by a busy moment.
const stuckSlept = 5 * stuckCheck

// quietWorking says whether s is working, with a process, and has shown no
// sign of life for stuckQuiet. The caller holds m.mu.
func (m *Manager) quietWorking(s *session, now time.Time) bool {
	return s.State == proto.StateWorking && s.term != nil && s.PID != 0 && !s.busy && now.Sub(s.lastSign) >= stuckQuiet
}

// sample takes one reading of a quiet session's processes, and says whether
// what devices are told of it changed. The caller holds m.mu.
func (m *Manager) sample(s *session, tree map[int]procstat.Metric, now time.Time) bool {
	if len(tree) == 0 {
		// Its processes could not be read, so nothing says it is idle.
		s.idle = nil
		return s.unmark()
	}
	w := s.idle
	if w == nil || w.pid != s.PID {
		s.idle = &idleWatch{pid: s.PID, since: now, at: now, procs: tree}
		return false
	}
	busy := busyBetween(w.procs, tree, now.Sub(w.at))
	w.at, w.procs = now, tree
	if busy {
		w.since = now
		return s.unmark()
	}
	switch {
	case s.StuckSince == "" && now.Sub(w.since) >= stuckIdleFor:
		s.stuckAt = now
		s.StuckSince = now.UTC().Format(time.RFC3339)
		m.o.Log.Printf("claude: %s may be stuck: no output, hook event or CPU for %s", s.Name, now.Sub(s.lastSign).Round(time.Minute))
		return true
	case s.StuckSince != "" && !s.StuckLong && now.Sub(s.stuckAt) >= stuckTell:
		s.StuckLong = true
		return true
	}
	return false
}

// busyBetween says whether a tree did anything between two samples gap
// apart: a process started or ended, or they used more than stuckCPU of one
// core between them.
func busyBetween(before, after map[int]procstat.Metric, gap time.Duration) bool {
	if len(before) != len(after) {
		return true
	}
	var used time.Duration
	for pid, now := range after {
		was, ok := before[pid]
		if !ok || was.Started != now.Started {
			return true
		}
		used += now.CPU - was.CPU
	}
	return float64(used) > stuckCPU*float64(gap)
}
