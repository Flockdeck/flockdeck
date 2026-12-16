package main

import (
	"bufio"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/internal/hostwait"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/proctree"
	"github.com/jmwri/flockdeck/internal/testiso"
)

// Sessions come back to their conversations, in their folders, with their
// names and pins, however their Claude Code stopped: the host quit, crashed
// or was killed, or restarted for an update, or Claude Code itself ended
// unexpectedly. The computer sleeping stops nothing. Each comes back once,
// whether it ran in the project folder, a worktree, a worktree set or as a
// helper; one the user ended, or whose Claude Code the user ended with /exit,
// does not. The host runs as its own process, built from this package, as an
// installed one does, with fakeclaude as its Claude Code.
func TestSessionsComeBackToTheirConversationsHoweverTheyStopped(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a host and restarts it five times")
	}
	freshState(t)
	launches := filepath.Join(t.TempDir(), "launches")
	t.Setenv("FAKE_LAUNCHES", launches)
	reply := filepath.Join(t.TempDir(), "spawned")
	t.Setenv("SPAWN_REPLY", reply)
	t.Setenv("SPAWN_ARGS", `{"task":"help","worktree":"help","repos":["web"]}`)
	buildOnPath(t, map[string]string{"./testdata/fakeclaude": "claude"})
	exe := builtHost(t)
	root := gittest.MultiRepo(t)

	// Hosts and windows started in a step outlive it, so are the test's.
	top := t
	host := startBuilt(top, exe)
	// The host an update starts is no process the test started, so it, and
	// every Claude Code, is ended here if still running.
	t.Cleanup(func() {
		end(host.pid)
		for _, l := range launchesIn(t, launches) {
			end(l.PID)
		}
	})
	c := host.dial(top)
	project := c.open(t, root)
	c.call(t, "team.setSpawnAsk", proto.SpawnAskParams{ProjectID: project.ProjectID, Ask: false}, nil)
	var roles proto.RoleList
	c.call(t, "team.roles.list", proto.Empty{}, &roles)
	lead := slices.IndexFunc(roles.Roles, func(r proto.AgentRole) bool { return r.MaySpawn })
	if lead < 0 {
		t.Fatalf("no role may start helpers: %+v", roles.Roles)
	}
	start := func(name string, p proto.SessionStartParams) proto.Session {
		t.Helper()
		p.ProjectID, p.Name, p.Cols, p.Rows, p.StartAnyway = project.ProjectID, name, 100, 30, true
		var s proto.Session
		c.call(t, "sessions.start", p, &s)
		launchOf(t, launches, s.ConversationID, 0)
		return s
	}
	plain := start("plain", proto.SessionStartParams{})
	c.call(t, "sessions.pin", proto.SessionPinParams{ID: plain.ID, Pinned: true}, nil)
	start("in a worktree", proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{Repo: "api"}, NewBranch: "tree"})
	start("in a set", proto.SessionStartParams{NewBranch: "set", Repos: []string{"api", "web"}})
	start("lead", proto.SessionStartParams{RoleID: roles.Roles[lead].ID})
	if said := waitFor(t, "the lead to start a helper", func() string { b, _ := os.ReadFile(reply); return string(b) }); !strings.Contains(said, "Started helper") {
		t.Fatalf("the lead's spawn was answered %q", said)
	}
	var team proto.TeamState
	c.call(t, "team.tree", proto.Empty{}, &team)
	if len(team.Helpers) != 1 {
		t.Fatalf("helpers %+v", team.Helpers)
	}
	helper := team.Helpers[0].SessionID
	ended := start("ended by the user", proto.SessionStartParams{})
	c.call(t, "sessions.end", proto.IDParams{ID: ended.ID}, nil)
	exited := start("exited by the user", proto.SessionStartParams{})
	c.call(t, "term.input", proto.TermInputParams{ID: exited.TermID, Data: "/exit\r"}, nil)
	waitFor(t, "/exit to end Claude Code", func() string {
		if s, ok := sessionIn(listed(t, c), exited.ID); ok && s.State == proto.StateExited {
			return "exited"
		}
		return ""
	})
	// A Claude Code that ends just before the host stops ended with it, as at
	// a sign-out, and comes back; this one ended well before.
	time.Sleep(endedWithHostWait)

	var want []proto.Session
	for _, s := range listed(t, c) {
		if s.ID != exited.ID {
			want = append(want, s)
		}
	}
	if !slices.ContainsFunc(want, func(s proto.Session) bool { return s.ID == helper }) || len(want) != 5 {
		t.Fatalf("sessions before the first restart: %+v", want)
	}
	for _, s := range want {
		launchOf(t, launches, s.ConversationID, 0)
	}
	cameBack := func(t *testing.T, c *testClient, since int) {
		t.Helper()
		back(t, c, launches, since, want, ended.ID, exited.ID)
	}

	// Each step goes on from the host the step before left running, so the
	// first to fail ends the test.
	if !t.Run("after the host quits", func(t *testing.T) {
		since := count(t, launches)
		c.call(t, "host.quit", proto.Empty{}, nil)
		host.exited(t)
		host = startBuilt(top, exe)
		c = host.dial(top)
		cameBack(t, c, since)
	}) {
		return
	}

	if !t.Run("after the host is killed", func(t *testing.T) {
		since := count(t, launches)
		host.kill(t)
		host = startBuilt(top, exe)
		c = host.dial(top)
		cameBack(t, c, since)
	}) {
		return
	}

	if !t.Run("the computer sleeping and waking stops nothing", func(t *testing.T) {
		since := count(t, launches)
		running := listed(t, c)
		pids := []int{host.cmd.Process.Pid}
		for _, s := range running {
			if s.PID != 0 {
				pids = append(pids, s.PID)
			}
		}
		// Whatever happens, nothing is left frozen.
		var frozen []int
		thaw := func() {
			for _, pid := range frozen {
				if err := freeze(pid, false); err != nil {
					t.Errorf("process %d: %v", pid, err)
				}
			}
			frozen = nil
		}
		defer thaw()
		for _, pid := range pids {
			if err := freeze(pid, true); err != nil {
				t.Fatal(err)
			}
			frozen = append(frozen, pid)
		}
		time.Sleep(frozenFor)
		thaw()
		c = host.dial(top)
		after := listed(t, c)
		for _, s := range running {
			now, ok := sessionIn(after, s.ID)
			if !ok || now.PID != s.PID || now.State != s.State {
				t.Errorf("%s was %s in process %d before the sleep and %+v after", s.Name, s.State, s.PID, now)
			}
		}
		time.Sleep(2 * time.Second)
		if n := count(t, launches); n != since {
			t.Errorf("%d Claude Codes started after the sleep", n-since)
		}
	}) {
		return
	}

	if !t.Run("after Claude Code ends unexpectedly", func(t *testing.T) {
		since := count(t, launches)
		s, _ := sessionIn(listed(t, c), plain.ID)
		p, err := os.FindProcess(s.PID)
		if err == nil {
			err = p.Kill()
		}
		if err != nil {
			t.Fatal(err)
		}
		l := launchOf(t, launches, s.ConversationID, since)
		if !slices.Contains(l.Args, "--resume") || !samePath(l.Dir, s.Checkout) {
			t.Errorf("started again with %q in %s", l.Args, l.Dir)
		}
		now := waitFor(t, "the session to start again", func() string {
			if x, ok := sessionIn(listed(t, c), s.ID); ok && x.PID == l.PID && x.State == proto.StateIdle {
				return x.Notice
			}
			return ""
		})
		if !strings.Contains(now, "started it again") {
			t.Errorf("the session's notice is %q", now)
		}
		if n := count(t, launches); n != since+1 {
			t.Errorf("%d Claude Codes started, want 1", n-since)
		}
	}) {
		return
	}

	if !t.Run("after the host restarts for an update", func(t *testing.T) {
		since := count(t, launches)
		c.call(t, "host.restart", proto.RestartParams{}, nil)
		next := host.next(t)
		if next.addr != host.addr || next.token != host.token {
			t.Errorf("the restarted host is at %s, not %s as before, or changed its token", next.addr, host.addr)
		}
		host.testHost = next
		c = host.dial(top)
		cameBack(t, c, since)
		// The new host is the process its Claude Codes run under: where an
		// update execs itself, still the first.
		if parent, ok := proctree.Parents()[listed(t, c)[0].PID]; ok {
			host.pid = parent
		}
	}) {
		return
	}
	// The last host was started by the one before, so only it can stop it.
	c.call(t, "host.quit", proto.Empty{}, nil)
	waitFor(t, "the last host to stop", func() string {
		if _, err := os.Stat(filepath.Join(stateDir(t), "host.json")); os.IsNotExist(err) {
			return "stopped"
		}
		return ""
	})
}

// frozenFor is how long the host and its Claude Codes stay frozen, as a
// computer asleep: just past the longest of the host's own waits that a
// short sleep should not upset (hostwait.Long: the history sweep, the ref
// watcher's rescan, the permission hold's margin and the timeouts of
// claude's commands), so each of them is overdue at the thaw. The host is
// built with those waits short, so that the freeze can be too.
const frozenFor = hostwait.Short + 2*time.Second

// endedWithHostWait is longer than the host counts a Claude Code that ended
// before it stopped as ended with it.
const endedWithHostWait = 4 * time.Second

// back checks that the sessions in want came back after the host restarted,
// each once: a launch since the launch numbered since, resuming its
// conversation in its folder, in the session's process, with its name, pin and
// worktrees as before, and the processes of before gone. The session the user
// ended stays off the list, and the one whose Claude Code the user ended stays
// stopped.
func back(t *testing.T, c *testClient, launches string, since int, want []proto.Session, ended, exited string) {
	t.Helper()
	// While they come back, none reads as stopped: each runs or is about to.
	for _, s := range listed(t, c) {
		if s.ID != exited && s.TermID == "" && !s.Resuming {
			t.Errorf("%s reads as stopped while the host starts it again: %+v", s.Name, s)
		}
	}
	for _, w := range want {
		l := launchOf(t, launches, w.ConversationID, since)
		if value := slices.Index(l.Args, "--resume"); value < 0 || l.Args[value+1] != w.ConversationID {
			t.Errorf("%s started with %q, not resuming %s", w.Name, l.Args, w.ConversationID)
		}
		if !samePath(l.Dir, w.Checkout) {
			t.Errorf("%s started in %s, not %s", w.Name, l.Dir, w.Checkout)
		}
		s := waitFor(t, w.Name+" to start again", func() string {
			if s, ok := sessionIn(listed(t, c), w.ID); ok && s.PID == l.PID && s.State == proto.StateIdle {
				return s.ID
			}
			return ""
		})
		got, _ := sessionIn(listed(t, c), s)
		if got.Name != w.Name || got.Pinned != w.Pinned || got.Checkout != w.Checkout || !slices.Equal(got.Worktrees, w.Worktrees) || got.ParentID != w.ParentID || got.Resuming {
			t.Errorf("%s came back as %+v, was %+v", w.Name, got, w)
		}
		// A killed host's Claude Codes end once the system takes down what it
		// ran, which a busy machine may take seconds to do.
		if w.PID != got.PID && !goneWithin(w.PID, 30*time.Second) {
			t.Errorf("%s's Claude Code of before, process %d, still runs", w.Name, w.PID)
		}
	}
	time.Sleep(2 * time.Second)
	all := launchesIn(t, launches)[since:]
	if len(all) != len(want) {
		t.Errorf("%d Claude Codes started for %d sessions: %+v", len(all), len(want), all)
	}
	list := listed(t, c)
	if len(list) != len(want)+1 {
		t.Errorf("listed %d sessions, want %d", len(list), len(want)+1)
	}
	if s, ok := sessionIn(list, ended); ok {
		t.Errorf("the session the user ended came back: %+v", s)
	}
	if s, ok := sessionIn(list, exited); !ok || s.TermID != "" || s.Resuming {
		t.Errorf("the session whose Claude Code the user ended is %+v", s)
	}
	for i := range want {
		want[i], _ = sessionIn(list, want[i].ID)
	}
}

// hostProcess is a host running as its own process, as an installed one does.
type hostProcess struct {
	*testHost
	cmd   *exec.Cmd
	lines <-chan string
	// done is closed once cmd's process has ended and been waited for. Until
	// then a host that has ended is a zombie on Unix, which reads as running.
	done <-chan struct{}
	// pid is the host's process: cmd's, until an update starts another.
	pid int
}

// end ends the process pid if it is running.
func end(pid int) {
	if pid == 0 || !alive(pid) {
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}

// builtHost builds this package's host, with the host's own waits short.
func builtHost(t *testing.T) string {
	t.Helper()
	return testiso.Program(t, ".", "flockdeck", "shortwaits")
}

// startBuilt starts the host exe in the test's own config folder. A host that
// is still running when the test ends is killed.
func startBuilt(t *testing.T, exe string) *hostProcess {
	t.Helper()
	if dir := stateDir(t); !strings.HasPrefix(strings.ToLower(dir), strings.ToLower(os.TempDir())) {
		t.Fatalf("the host would keep its state in %s, outside the temporary folder", dir)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "serve")
	cmd.Stdout = w
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		select {
		case <-done:
		default:
			_ = cmd.Process.Kill()
			<-done
		}
	})
	lines := make(chan string, 16)
	// A host an update restarts writes to the same output.
	go func() {
		defer close(lines)
		read := bufio.NewScanner(r)
		for read.Scan() {
			lines <- read.Text()
		}
	}()
	p := &hostProcess{cmd: cmd, lines: lines, done: done, pid: cmd.Process.Pid}
	p.testHost = p.next(t)
	return p
}

// next waits for a host to say where it is.
func (p *hostProcess) next(t *testing.T) *testHost {
	t.Helper()
	timeout := time.After(time.Minute)
	for {
		select {
		case line, ok := <-p.lines:
			if !ok {
				t.Fatal("the host stopped before it said where it is")
			}
			at, found := strings.CutPrefix(line, "Flockdeck is at ")
			if !found {
				continue
			}
			page, err := url.Parse(strings.TrimSpace(at))
			if err != nil {
				t.Fatal(err)
			}
			return &testHost{addr: page.Host, token: strings.TrimPrefix(page.Fragment, proto.TokenFragment+"=")}
		case <-timeout:
			t.Fatal("no host said where it is")
		}
	}
}

// exited waits for the host's process to end by itself.
func (p *hostProcess) exited(t *testing.T) {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(2 * time.Minute):
		t.Fatal("waited two minutes for the host's process to end")
	}
}

// kill ends the host's process at once, as a crash or the task manager does.
func (p *hostProcess) kill(t *testing.T) {
	t.Helper()
	if err := p.cmd.Process.Kill(); err != nil {
		select {
		case <-p.done:
		default:
			t.Fatal(err)
		}
	}
	p.exited(t)
}

// stateDir is where the host keeps its state for this test.
func stateDir(t *testing.T) string {
	cfg, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(cfg, "flockdeck-ide")
}

// fakeLaunch is a start of fakeclaude, as it records it.
type fakeLaunch struct {
	PID  int      `json:"pid"`
	Dir  string   `json:"dir"`
	Args []string `json:"args"`
}

// conversation is the conversation the launch resumed or began.
func (l fakeLaunch) conversation() string {
	for _, flag := range []string{"--resume", "--session-id"} {
		if i := slices.Index(l.Args, flag); i >= 0 && i+1 < len(l.Args) {
			return l.Args[i+1]
		}
	}
	return ""
}

func launchesIn(t *testing.T, path string) []fakeLaunch {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []fakeLaunch
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var l fakeLaunch
		if line != "" && json.Unmarshal([]byte(line), &l) == nil {
			out = append(out, l)
		}
	}
	return out
}

func count(t *testing.T, path string) int { return len(launchesIn(t, path)) }

// launchOf waits for a launch of the conversation from the launch numbered
// since on, and returns the first.
func launchOf(t *testing.T, path, conversation string, since int) fakeLaunch {
	t.Helper()
	var found fakeLaunch
	waitFor(t, "a launch of conversation "+conversation, func() string {
		all := launchesIn(t, path)
		for _, l := range all[min(since, len(all)):] {
			if l.conversation() == conversation {
				found = l
				return "found"
			}
		}
		return ""
	})
	return found
}

func listed(t *testing.T, c *testClient) []proto.Session {
	t.Helper()
	var list proto.SessionList
	c.call(t, "sessions.list", proto.Empty{}, &list)
	return list.Sessions
}

func sessionIn(list []proto.Session, id string) (proto.Session, bool) {
	i := slices.IndexFunc(list, func(s proto.Session) bool { return s.ID == id })
	if i < 0 {
		return proto.Session{}, false
	}
	return list[i], true
}

// goneWithin reports whether the process pid has ended, or ends within d.
func goneWithin(pid int, d time.Duration) bool {
	for end := time.Now().Add(d); alive(pid); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			return false
		}
	}
	return true
}

// waitFor calls f until it returns something, for up to two minutes, and
// fails the test, saying what it waited for, if it never does.
func waitFor(t *testing.T, what string, f func() string) string {
	t.Helper()
	for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if got := f(); got != "" {
			return got
		}
	}
	t.Fatalf("waited two minutes for %s", what)
	return ""
}
