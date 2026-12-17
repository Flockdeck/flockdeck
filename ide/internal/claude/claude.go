// Package claude runs Claude Code sessions: it starts the CLI in a terminal
// with a generated --settings file, receives the hook events that say what it
// is doing, and keeps the list of sessions. It never edits the user's or a
// project's settings.
package claude

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/diskroom"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/internal/term"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// Terminal is the process a session runs in.
type Terminal interface {
	ID() string
	PID() int
	Done() <-chan struct{}
	ExitCode() int
	Close() error
	Input([]byte) error
}

// Terminals starts terminals.
type Terminals interface {
	Start(term.Spec) (Terminal, error)
}

type hostTerminals struct{ m *term.Manager }

func (h hostTerminals) Start(s term.Spec) (Terminal, error) {
	t, err := h.m.Start(s)
	if err != nil {
		return nil, err
	}
	return hostTerm{t}, nil
}

// hostTerm is a host terminal whose output a session reads.
type hostTerm struct{ *term.Term }

func (h hostTerm) Output(budget term.Budget) OutputReader { return h.Follow(budget) }

// Hosted is the host's terminal manager as Terminals.
func Hosted(m *term.Manager) Terminals { return hostTerminals{m} }

// Projects is what sessions need of the project list.
type Projects interface {
	Get(id string) (proto.Project, error)
	Checkout(proto.CheckoutParams) (string, error)
}

// Options configures a Manager.
type Options struct {
	StateDir  string
	Projects  Projects
	Terminals Terminals
	// Self is the program hooks run, and Endpoint where they post to.
	Self     string
	Endpoint string
	// Broadcast tells clients of an event. It must not block.
	Broadcast func(event string, data any)
	Log       *log.Logger
	// Program is the claude to run; empty means the one on PATH.
	Program string
	// Keys gives the API key variables of a project's sessions. It may be nil.
	Keys func(projectID string) []string
	// Team gives roles and is told of sessions. It may be nil.
	Team Team
	// Status takes the figures of sessions' status lines. It may be nil.
	Status StatusSink
	// History keeps the files sessions edit, before and after. It may be nil.
	History History
	// Memory is asked before a session the user starts, and before one whose
	// Claude Code ended unexpectedly is started again. It may be nil.
	Memory Memory
	// Providers gives the provider a session runs on and readies its server.
	// It may be nil: every session then runs on Anthropic.
	Providers Providers
	// Limits is told when a turn on Anthropic ends on a limit, or ends well.
	// It may be nil.
	Limits Limits
	// Disk is told of writes of sessions.json the disk refused, and of the
	// one that works after them. It may be nil.
	Disk *diskroom.Watch
}

// Limits keeps whether the Anthropic sign-in has run out. Its methods are
// called with the manager locked and must not call back into it.
type Limits interface {
	Hit(reason proto.LimitReason)
	Restore(reason proto.LimitReason, resetsAt int64)
	Clear()
	State() proto.Limits
}

// Memory says whether starting another session would leave the computer
// short of memory.
type Memory interface {
	// BeforeStart is nil when a session may start beside the running ones,
	// whose processes are running, or the question to ask the user.
	BeforeStart(running []int) error
}

// History keeps versions of files. Its methods are called without the
// manager's lock. Before an edit tool runs Record must have read the file.
type History interface {
	Record(dir, rel string, by proto.HistoryAuthor)
	// ShellStarted and ShellEnded bound a session's shell command in dir, so
	// that what changes there meanwhile is credited to it. An empty id ends
	// every command of the session.
	ShellStarted(dir, session, id string, by proto.HistoryAuthor)
	ShellEnded(dir, session, id string)
}

// Team is what sessions need of roles and helpers.
type Team interface {
	Role(id string) (proto.AgentRole, bool)
	// Event is called with the manager locked and must not call back into it.
	Event(s proto.Session, final string)
	Handover(sessionID string) string
}

type session struct {
	proto.Session
	term Terminal
	// filesSent is how many of FilesTouched the last session.changed carried.
	filesSent int
	// lastSign is when it last showed life: output, a hook event, a change
	// of state or a launch. idle watches its processes once it has been quiet,
	// and stuckAt is when it was marked as maybe stuck (see stuck.go).
	lastSign time.Time
	idle     *idleWatch
	stuckAt  time.Time
	// agents are the subagents running, by id; shells is the background count
	// of the last Stop, which covers what the events do not.
	agents  map[string]bool
	shells  int
	stopped bool // the last turn event was a stop
	named   bool // the name was chosen or taken from a prompt
	busy    bool // being restarted or ended
	typing  bool // the queued prompt is about to be typed
	// moving says the move to MovingTo has started.
	moving bool
	// queuedIn is the conversation the queued prompt was written for.
	queuedIn string
	cards    bool   // this launch holds permission requests for devices
	final    string // the answer the last stop reported
	asking   int    // spawns of it the user is being asked about
	deskRan  bool   // the screen showed a permission answered at the desk
	// resume says the session had a process when the last host stopped, and
	// is to be started again.
	resume bool
	// cut says the last host stopped in the middle of the session's turn,
	// which a launch resuming the conversation does not go on with.
	cut bool
	// begun is closed once the launch has started, by its first hook, or is
	// held at a question it shows before then, which the user answers in
	// their own time. It stays closed for the rest of the launch.
	begun chan struct{}
	// exitedAt is when watch saw the process end; zero while it runs.
	exitedAt time.Time
	// projectGone says the session's project was forgotten, so it is not
	// started again after a restart.
	projectGone bool
	// prompt and images are what the session was started with, until Claude
	// takes them. A launch stopped before then has no conversation stored,
	// so its next launch is given them again.
	prompt string
	images []string
	// said is whether something was said in the session's conversation, so
	// that Claude has stored it and a launch that finds it gone says so.
	said bool
	// keyed says the launch signs in with an API key, a token for a gateway,
	// a cloud provider or an apiKeyHelper rather than a subscription.
	keyed bool
	// cleared says the person cleared the limit it ran into, so the next host
	// does not tell the limits of it again.
	cleared bool
	// ranOut says Anthropic was known to have run out as the event being
	// applied came.
	ranOut bool
	// launchNotice is the notice its next launch starts with.
	launchNotice string
	// screenLost marks a launch whose screen the host stopped following,
	// whose notice stays until the session is started again.
	screenLost bool
	// revived is when the host last started it again after its Claude Code
	// ended unexpectedly, oldest first, within reviveWindow.
	revived []time.Time
	// held is the provider its running launch holds, to be released when
	// that launch ends.
	held onProvider
}

// saved is a session as sessions.json keeps it. Live says it had a process
// when the file was written, so that a host that stops with it running, for
// an update say, starts it again the next time.
type saved struct {
	proto.Session
	Live   bool     `json:"live,omitempty"`
	Prompt string   `json:"prompt,omitempty"`
	Images []string `json:"images,omitempty"`
	Said   bool     `json:"said,omitempty"`
	// Keyed says its last launch signed in with an API key, so a limit it
	// ran into was not the subscription's.
	Keyed bool `json:"keyed,omitempty"`
	// Cleared says the person cleared the limit it ran into.
	Cleared bool `json:"cleared,omitempty"`
	// InTurn says the session was working, or asking the user, as it was
	// saved: a host that stopped then cut its turn short.
	InTurn bool `json:"inTurn,omitempty"`
}

// Manager holds the sessions.
type Manager struct {
	o         Options
	hookToken string
	version   versionCache

	mu       sync.Mutex
	sessions []*session
	stopping bool // the host is stopping, and the processes end with it
	stats    sampler
	// processes reads the process trees of quiet sessions, for checkStuck.
	processes ProcessSampler
	// working has a mark when a session is told of as working, to wake
	// WatchStuck, which sleeps while none is.
	working chan struct{}
	// stuckChecked is when checkStuck last ran, to tell a computer that
	// slept between two checks.
	stuckChecked time.Time
	requests     []*request // oldest first; memory only
	screens      screenBudget
	titles       titles
	places       places
	// dirty says sessions.json is behind the sessions; saveTimer is the
	// write that will catch it up. writing keeps writes one at a time.
	dirty     bool
	saveTimer *time.Timer
	saveEvery time.Duration
	writing   sync.Mutex
	// saveFile writes sessions.json. A failed write is tried again after
	// retryEvery, and only the first of a run of failures is logged.
	saveFile   func(path string, v any) error
	retryEvery time.Duration
	saveFailed bool

	goos  string
	hold  time.Duration
	quiet time.Duration
	// typeAfter is how long a session is at its prompt before its queued
	// prompt is typed.
	typeAfter time.Duration
	// searchRead and exportRead are how many bytes of transcripts one search
	// and one export read at most.
	searchRead, exportRead int64
	// pageTurns and pageRead are how many messages one page of a
	// conversation holds at most, and how many bytes reading it reads.
	pageTurns   int
	pageRead    int64
	going       time.Duration
	again       time.Duration // how long StartAgain waits for one session to start
	reviveAfter time.Duration // how long after an unexpected end a session is started again
	clock       func() time.Time
	// startingAgain is held while the host starts a session again, after a
	// restart or an unexpected end, and until it has begun: see startOneAgain.
	startingAgain sync.Mutex
}

// New returns a manager holding the sessions the last run saved, each in state
// "unknown" and with no process, or "limited" with the limit it ran into
// while that has not reset. StartAgain starts those that were running,
// and SweepUploads deletes their old uploads.
func New(o Options) (*Manager, error) {
	if o.Log == nil {
		o.Log = log.New(io.Discard, "", 0)
	}
	if o.Broadcast == nil {
		o.Broadcast = func(string, any) {}
	}
	m := &Manager{o: o, hookToken: id.New(32), goos: runtime.GOOS, hold: holdFor, quiet: quietFor, typeAfter: typeAfter, searchRead: maxSearchRead, exportRead: maxExportRead, pageTurns: maxPageTurns, pageRead: maxPageRead, going: goingFor, again: startAgainWait, reviveAfter: reviveAfter, clock: time.Now, saveEvery: saveEvery, saveFile: statefile.Save, retryEvery: retrySave, processes: procTrees{}, working: make(chan struct{}, 1)}
	var list []saved
	_, _, err := statefile.Recover(m.savedPath(), &list)
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		s := x.Session
		if !validID(s.ID) {
			continue
		}
		s.State, s.StateSince = proto.StateUnknown, now()
		if s.Limit != nil && s.Limit.ResetsAt > 0 && time.Unix(s.Limit.ResetsAt, 0).Before(m.clock()) {
			s.Limit = nil
		}
		if s.Limit != nil {
			s.State = proto.StateLimited
		}
		if s.FilesTouched == nil {
			s.FilesTouched = []string{}
		}
		m.sessions = append(m.sessions, &session{Session: s, named: true, resume: x.Live, cut: x.Live && x.InTurn, queuedIn: s.ConversationID, prompt: x.Prompt, images: x.Images, said: x.Said, keyed: x.Keyed, cleared: x.Cleared})
	}
	m.dropLeftSettings()
	m.restoreLimit()
	return m, nil
}

// restoreLimit tells the limits of the subscription's limit that sessions
// restored as limited ran into, with the latest reset time among them.
func (m *Manager) restoreLimit() {
	if m.o.Limits == nil {
		return
	}
	var last *proto.SessionLimit
	for _, s := range m.sessions {
		if s.Limit != nil && !s.keyed && !s.cleared && provider.IsDefaultID(s.Provider) && (last == nil || s.Limit.ResetsAt > last.ResetsAt) {
			last = s.Limit
		}
	}
	if last != nil {
		m.o.Limits.Restore(last.Reason, last.ResetsAt)
	}
}

// LimitCleared says the person cleared the subscription's limit. The sessions
// that ran into it stay as they are, but the next host does not bring the
// limit back from them: credit that ran out has no reset time, so it came
// back with every restart until a turn on Anthropic ended well.
func (m *Manager) LimitCleared() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s.Limit != nil && !s.cleared {
			s.cleared = true
			m.save()
		}
	}
}

// UsageReset ends the limit of each session that ran out of Claude usage and
// whose reset time has come. Kept until a message was sent, a session went on
// saying it was out "until 14:00" at 16:00, and the next morning after a
// night's sleep, offering to move it elsewhere meanwhile; only a restart of
// the host let it go. Its turn ended when it ran out, so it rests as idle,
// or, with no Claude Code running, unknown, as a restart leaves it.
func (m *Manager) UsageReset() {
	now := m.clock()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s.State != proto.StateLimited || s.Limit == nil || s.Limit.ResetsAt == 0 || time.Unix(s.Limit.ResetsAt, 0).After(now) {
			continue
		}
		s.Limit = nil
		if s.term != nil {
			s.rest(proto.StateIdle)
		} else {
			s.rest(proto.StateUnknown)
		}
		m.save()
		m.changed(s)
	}
}

func (m *Manager) savedPath() string { return filepath.Join(m.o.StateDir, "sessions.json") }

// saveEvery is the least time between writes of sessions.json. A hook can
// change a session many times a second; each change marks the file to be
// written, and one write takes them all.
const saveEvery = 300 * time.Millisecond

// retrySave is how long after a write of sessions.json failed it is tried
// again, when no change has asked for one sooner.
const retrySave = 5 * time.Second

// save has what outlives the host written soon, outside m.mu. Stop writes
// what is still to be written. The caller holds m.mu.
func (m *Manager) save() {
	m.dirty = true
	if m.saveTimer == nil {
		m.saveTimer = time.AfterFunc(m.saveEvery, m.flush)
	}
}

// flush writes sessions.json now if a change is waiting. Writes are one at a
// time, so the last one written holds the newest sessions.
func (m *Manager) flush() {
	defer guard.Recover("saving the session list")
	m.writing.Lock()
	defer m.writing.Unlock()
	m.mu.Lock()
	if m.saveTimer != nil {
		m.saveTimer.Stop()
		m.saveTimer = nil
	}
	if !m.dirty {
		m.mu.Unlock()
		return
	}
	m.dirty = false
	list := m.snapshot()
	m.mu.Unlock()
	err := m.saveFile(m.savedPath(), list)
	if err == nil {
		m.saveFailed = false
		m.o.Disk.Wrote()
		return
	}
	// The sessions are still to be written: a full disk, say, has room again
	// later, and the host goes on without a restart. Losing the change instead
	// kept the old list on disk until some other change came along.
	if !m.o.Disk.Refused("the session list", err) && !m.saveFailed {
		m.o.Log.Printf("claude: saving sessions: %v", err)
	}
	m.saveFailed = true
	m.mu.Lock()
	m.dirty = true
	if m.saveTimer == nil {
		m.saveTimer = time.AfterFunc(m.retryEvery, m.flush)
	}
	m.mu.Unlock()
}

// snapshot is what sessions.json keeps of the sessions. The caller holds
// m.mu.
func (m *Manager) snapshot() []saved {
	list := make([]saved, 0, len(m.sessions))
	for _, s := range m.sessions {
		x := s.Session
		x.FilesTouched = slices.Clone(x.FilesTouched)
		x.State, x.StateSince, x.WaitingFor, x.Tool = "", "", "", ""
		x.ExitCode, x.PID, x.TermID, x.LaunchID, x.Background = nil, 0, "", "", 0
		live := !s.projectGone && (s.resume || s.term != nil && s.State != proto.StateExited)
		inTurn := s.cut || s.term != nil && (s.State == proto.StateWorking || s.State == proto.StateWaiting)
		list = append(list, saved{Session: x, Live: live, Prompt: s.prompt, Images: slices.Clone(s.images), Said: s.said, Keyed: s.keyed, Cleared: s.cleared, InTurn: live && inTurn})
	}
	return list
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// newID returns a version 4 UUID, which --session-id requires.
func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// validID keeps an id safe as part of a file name and as an argument.
var validID = id.Valid

// view is a copy of a session safe to hand out. The caller holds m.mu.
func (s *session) view() proto.Session {
	x := s.brief()
	x.FilesTouched = slices.Clone(s.FilesTouched)
	return x
}

// brief is view without the files touched, for those that do not read them.
func (s *session) brief() proto.Session {
	x := s.Session
	x.FilesTouched = nil
	x.Resuming = s.resume && !s.projectGone
	return x
}

// changed tells the devices of the session, and types its queued prompt once
// it is at its prompt. The caller holds m.mu.
func (m *Manager) changed(s *session) {
	if s.Queued != "" && s.queuedIn != s.ConversationID {
		// Written for a conversation the session no longer holds, and said,
		// so that it is not gone without a word.
		s.Queued = ""
		s.Notice = strings.TrimSpace(s.Notice + " " + queuedDropped)
		m.save()
	}
	// The files touched only grow: the devices keep the list they have
	// until it is longer.
	x := s.brief()
	if len(s.FilesTouched) != s.filesSent {
		x.FilesTouched, s.filesSent = slices.Clone(s.FilesTouched), len(s.FilesTouched)
	}
	m.o.Broadcast("session.changed", x)
	if s.State == proto.StateWorking {
		select {
		case m.working <- struct{}{}:
		default:
		}
	}
	m.moveQueued(s)
	m.typeQueued(s)
}

func (s *session) setState(state proto.SessionState) {
	if s.State != state {
		s.State, s.StateSince = state, now()
		// A change of state is a sign of life; the watch of its processes, if
		// any, starts over once it is quiet again.
		s.idle = nil
		s.unmark()
	}
	if state != proto.StateWaiting {
		s.WaitingFor = ""
	}
}

func (m *Manager) find(id string) (*session, error) {
	for _, s := range m.sessions {
		if s.ID == id {
			return s, nil
		}
	}
	return nil, api.Errorf(proto.CodeNotFound, "that session is gone")
}

// tell passes a session's state to the team. The caller holds m.mu.
func (m *Manager) tell(s *session) {
	if m.o.Team != nil {
		m.o.Team.Event(s.brief(), s.final)
	}
}

// Token is what a session's processes present to the host's loopback
// endpoints.
func (m *Manager) Token() string { return m.hookToken }

// Caller is the running session a launch belongs to.
func (m *Manager) Caller(sessionID, launchID string) (proto.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.find(sessionID)
	if err != nil || launchID == "" || s.LaunchID != launchID || s.State == proto.StateExited {
		return proto.Session{}, api.Errorf(proto.CodeForbidden, "no such session")
	}
	return s.view(), nil
}

// List returns the sessions in the order they were started.
func (m *Manager) List() []proto.Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]proto.Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s.view())
	}
	return out
}

// RunningIn says whether a session's process is running in a folder or under
// it, or in a worktree set that holds it.
func (m *Manager) RunningIn(dir string) bool {
	return slices.ContainsFunc(m.List(), func(s proto.Session) bool {
		return s.PID != 0 && s.State != proto.StateExited && m.in(dir, s)
	})
}

// QuietIn says whether every session in a folder, as RunningIn finds them,
// has ended its turn or ended: none is starting, working or waiting on an
// answer that may set it working at once, and none is in a state not yet
// known since a restart.
func (m *Manager) QuietIn(dir string) bool {
	return !slices.ContainsFunc(m.List(), func(s proto.Session) bool {
		switch s.State {
		case proto.StateIdle, proto.StateFinished, proto.StateLimited, proto.StateExited:
			return false
		}
		return m.in(dir, s)
	})
}

// in says whether session s runs in dir or under it, or in a worktree set
// that holds it.
func (m *Manager) in(dir string, s proto.Session) bool {
	if files.InDir(dir, s.Checkout) {
		return true
	}
	// A session in a worktree set runs in each of its worktrees.
	if !files.InDir(s.Checkout, dir) {
		return false
	}
	root, err := m.home(s.ProjectID)
	return err == nil && files.SetMembers(root, s.Checkout) != nil
}

const maxName = 60

// shorten is the first line of text, at most maxName characters, without what
// a screen would not show: a name with a bidi override or an escape sequence
// could pass for another.
func shorten(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case api.Hidden(string(r), ""):
			return -1
		}
		return r
	}, line)
	line = strings.TrimSpace(line)
	if utf8.RuneCountInString(line) > maxName {
		line = string([]rune(line)[:maxName])
	}
	return line
}

// Rename changes a session's name.
func (m *Manager) Rename(id, name string) (proto.Session, error) {
	name = strings.TrimSpace(name)
	if name == "" || name != shorten(name) {
		return proto.Session{}, api.Errorf(proto.CodeInvalid, "a name is 1 to %d characters on one line", maxName)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.find(id)
	if err != nil {
		return proto.Session{}, err
	}
	s.Name, s.named = name, true
	m.save()
	m.changed(s)
	return s.view(), nil
}

// Pin pins a session to the top of the lists, or unpins it.
func (m *Manager) Pin(id string, pinned bool) (proto.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.find(id)
	if err != nil {
		return proto.Session{}, err
	}
	if s.Pinned != pinned {
		s.Pinned = pinned
		m.save()
		m.changed(s)
	}
	return s.view(), nil
}

// claim marks a session as being worked on, so two restarts cannot both start
// a process for it.
func (m *Manager) claim(id string) (*session, Terminal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.find(id)
	if err != nil {
		return nil, nil, err
	}
	if s.busy {
		return nil, nil, api.Errorf(proto.CodeConflict, "that session is already being restarted or ended")
	}
	s.busy = true
	return s, s.term, nil
}

// endWait is how long End waits for an ended process's terminal to finish,
// for its exit code. A terminal reads output for up to a second after the end.
const endWait = 2 * time.Second

// End stops a session's process and takes it off the list. The conversation
// stays and can be resumed.
func (m *Manager) End(id string) error {
	s, t, err := m.claim(id)
	if err != nil {
		return err
	}
	code := -1
	if t != nil {
		_ = t.Close()
		// Close returns once the process is gone; its exit code is known once
		// the terminal has also read the last of its output.
		select {
		case <-t.Done():
		case <-time.After(endWait):
		}
		code = t.ExitCode()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closeRequests(s.ID, proto.OutcomeExpired)
	// watch skips a session being ended, so the team hears of the end here; a
	// helper would otherwise stay "working" in the tree.
	s.setState(proto.StateExited)
	s.ExitCode, s.Tool, s.PID, s.Background = &code, "", 0, 0
	m.releaseHeld(s)
	m.tell(s)
	m.sessions = slices.DeleteFunc(m.sessions, func(x *session) bool { return x == s })
	m.removeSettings(s.ID)
	m.save()
	m.o.Broadcast("session.exited", proto.SessionExited{ID: id, ExitCode: code, Ended: true})
	return nil
}

// watch records the end of a session's process, unless the session has since
// been given another.
func (m *Manager) watch(s *session, t Terminal) {
	defer guard.Recover("watching a session")
	<-t.Done()
	m.mu.Lock()
	defer m.mu.Unlock()
	// A process that ends with the host is left as running, to be started
	// again by the next one.
	if m.stopping || s.term != t || s.busy || !slices.Contains(m.sessions, s) {
		return
	}
	code := t.ExitCode()
	m.closeRequests(s.ID, proto.OutcomeExpired)
	// An ended session is not moved: Move back offers it again.
	s.MovingTo = ""
	s.setState(proto.StateExited)
	s.ExitCode, s.Tool, s.PID, s.Background = &code, "", 0, 0
	s.agents, s.shells = nil, 0
	s.exitedAt = m.clock()
	m.releaseHeld(s)
	m.revive(s, t, code)
	m.tell(s)
	m.changed(s)
	m.save()
	m.o.Broadcast("session.exited", proto.SessionExited{ID: s.ID, ExitCode: code})
}

// Register adds the session and request methods to srv.
func Register(srv *api.Server, m *Manager) {
	registerRequests(srv, m)
	srv.Handle("sessions.moveTo", api.Func(func(ctx context.Context, _ *api.Conn, p proto.SessionMoveParams) (proto.Session, error) {
		return m.MoveTo(ctx, p)
	}))
	srv.Handle("claude.status", api.Func(func(ctx context.Context, _ *api.Conn, p proto.ClaudeStatusParams) (proto.ClaudeStatus, error) {
		return m.Account(ctx, p.ProjectID), nil
	}))
	if projects, ok := m.o.Projects.(interface {
		SetModel(id, model string) (proto.Project, error)
	}); ok {
		srv.Handle("settings.setModel", api.Func(func(_ context.Context, _ *api.Conn, p proto.ModelParams) (proto.Project, error) {
			if err := m.CheckModel(p.Model); err != nil {
				return proto.Project{}, err
			}
			return projects.SetModel(p.ProjectID, p.Model)
		}))
	}
	srv.Handle("sessions.list", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.SessionList, error) {
		return proto.SessionList{Sessions: m.List()}, nil
	}))
	srv.Handle("sessions.start", api.Func(func(ctx context.Context, _ *api.Conn, p proto.SessionStartParams) (proto.Session, error) {
		return m.Start(ctx, p)
	}))
	srv.Handle("sessions.preview", api.Func(func(_ context.Context, _ *api.Conn, p proto.SessionStartParams) (proto.SessionPreview, error) {
		return m.Preview(p)
	}))
	srv.Handle("sessions.resume", api.Func(func(ctx context.Context, _ *api.Conn, p proto.SessionResumeParams) (proto.Session, error) {
		return m.Resume(ctx, p)
	}))
	srv.Handle("sessions.restart", api.Func(func(ctx context.Context, _ *api.Conn, p proto.IDParams) (proto.Session, error) {
		return m.Restart(ctx, p.ID)
	}))
	srv.Handle("sessions.rename", api.Func(func(_ context.Context, _ *api.Conn, p proto.RenameParams) (proto.Session, error) {
		return m.Rename(p.ID, p.Name)
	}))
	srv.Handle("sessions.pin", api.Func(func(_ context.Context, _ *api.Conn, p proto.SessionPinParams) (proto.Session, error) {
		return m.Pin(p.ID, p.Pinned)
	}))
	srv.Handle("sessions.queue", api.Func(func(_ context.Context, _ *api.Conn, p proto.SessionQueueParams) (proto.Session, error) {
		return m.Queue(p.ID, p.Text, p.Was)
	}))
	srv.Handle("sessions.end", api.Func(func(_ context.Context, _ *api.Conn, p proto.IDParams) (proto.Empty, error) {
		return proto.Empty{}, m.End(p.ID)
	}))
	srv.Handle("sessions.search", api.Func(func(ctx context.Context, _ *api.Conn, p proto.SessionSearchParams) (proto.SessionSearchResult, error) {
		return m.Search(ctx, p.ProjectID, p.Query)
	}))
	srv.Handle("sessions.turns", api.Func(func(_ context.Context, _ *api.Conn, p proto.TurnsParams) (proto.TurnsPage, error) {
		return m.Turns(p.ProjectID, p.ConversationID, p.After)
	}))
	srv.Handle("sessions.transcript", api.Func(func(ctx context.Context, c *api.Conn, p proto.TranscriptParams) (proto.TranscriptResult, error) {
		name, text, err := m.Transcript(p.ProjectID, p.ConversationID)
		if err != nil {
			return proto.TranscriptResult{}, err
		}
		release, err := c.Reserve(int64(len(text)))
		if err != nil {
			return proto.TranscriptResult{}, err
		}
		id, err := c.Stream(ctx, func(s *api.Stream) error {
			// A client that resets the stream has stopped wanting it.
			_, _ = s.Write(text)
			return nil
		}, release)
		if err != nil {
			release()
		}
		return proto.TranscriptResult{Stream: id, Size: int64(len(text)), Name: name}, err
	}))
	srv.Handle("sessions.listEarlier", api.Func(func(_ context.Context, _ *api.Conn, p proto.ProjectParams) (proto.EarlierList, error) {
		return m.Earlier(p.ProjectID)
	}))
	srv.Handle("sessions.stats", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.SessionStatsList, error) {
		return m.Stats(), nil
	}))
	srv.Handle("sessions.attachImage", api.Func(func(ctx context.Context, c *api.Conn, p proto.AttachImageParams) (proto.AttachImageResult, error) {
		checkout, path, err := m.imagePath(p)
		if err != nil {
			return proto.AttachImageResult{}, err
		}
		// The upload is held whole until it is checked, so it counts against
		// what the connection may hold, as files.write does.
		release, err := c.Reserve(p.Size)
		if err != nil {
			return proto.AttachImageResult{}, err
		}
		id, err := c.Stream(ctx, func(s *api.Stream) error { return saveImage(s, checkout, path, p.Size) }, release)
		if err != nil {
			release()
		}
		return proto.AttachImageResult{Stream: id, Path: path}, err
	}))
}
