package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/internal/acp/bridge"
	"github.com/jmwri/flockdeck/internal/layout"
	"github.com/jmwri/flockdeck/internal/session"
	"github.com/jmwri/flockdeck/internal/spend"
	"github.com/jmwri/flockdeck/internal/store"
	"github.com/jmwri/flockdeck/internal/workspace"
)

// The workspace is not safe for concurrent mutation, and it is now reached
// from several connection goroutines rather than from one UI loop. Every read
// and write of it is funnelled through a single owner goroutine; `do` queues
// work onto it.
func (s *Server) do(fn func()) {
	select {
	case s.cmds <- fn:
	case <-s.closed:
	}
}

// ask runs fn on the workspace goroutine and returns what it produced. ok is
// false when no answer is coming: the server closed first -- do drops work once
// it is shutting down -- or fn panicked. A caller left waiting for an answer
// that never comes strands the connection or request it is serving, and many
// ask from a window's own read loop, so that window would go on looking
// connected while ignoring everything it was sent.
func ask[T any](s *Server, fn func() T) (v T, ok bool) {
	done := make(chan T, 1)
	failed := make(chan struct{})
	s.do(func() {
		defer func() {
			if r := recover(); r != nil {
				close(failed)
				// guard reports it to every window, as it always has.
				panic(r)
			}
		}()
		done <- fn()
	})
	select {
	case v = <-done:
		return v, true
	case <-failed:
		return v, false
	case <-s.closed:
		return v, false
	}
}

// runLoop owns the workspace. It closes loopDone as it returns, which is what
// Stopped reports.
func (s *Server) runLoop() {
	defer close(s.loopDone)
	for {
		select {
		case <-s.closed:
			return
		case fn := <-s.cmds:
			// With changes queued and the server closed, select takes either
			// at random, so this went on applying queued changes after Close
			// had returned -- beside the shutdown saving and then closing the
			// very workspace they changed. One taken off the queue once the
			// server has closed is dropped instead; ask and everything else
			// waiting on an answer stop waiting on closed.
			select {
			case <-s.closed:
				return
			default:
			}
			s.guard("applying a change to the workspace", fn)
		}
	}
}

// Stopped is closed once the workspace goroutine has let go of the workspace
// for good: after Close, and after the change it was applying as the server
// closed has run its course. Until then the workspace is still that
// goroutine's, and saving or closing it from anywhere else races it.
func (s *Server) Stopped() <-chan struct{} { return s.loopDone }

// guard runs fn and survives a panic in it.
//
// A panic in any goroutine ends the process, and ending this process kills
// every agent running under it — work in progress in a dozen panes, thrown
// away because one command from the window reached a pane or a tab that had
// gone. The agents are the valuable thing here and they are not what failed,
// so the panic is reported and the interface carries on. The stack goes to
// the console, where a crash would have put it, and to error.log, and the
// windows are told, since the person watching is otherwise left with a click
// that did nothing.
func (s *Server) guard(doing string, fn func()) {
	defer s.survive(doing)
	fn()
}

// guardFor is guard for a command from one window, which alone is told.
func (s *Server) guardFor(c *controlClient, doing string, fn func()) {
	defer s.surviveFor(c, doing)
	fn()
}

// survive is guard for a goroutine's own body: deferred first thing in it, it
// keeps a panic in the goroutine's work from ending the process. A reply to a
// window is worked out on a goroutine of its own, reading transcripts, git's
// output and files other programs write -- and a panic on a goroutine nothing
// recovers takes every agent in every project down with it, over one reply to
// one window.
//
// It is for work no one window asked for, and every window is told. Work done
// for one window defers surviveFor instead.
func (s *Server) survive(doing string) {
	if r := recover(); r != nil {
		s.reportPanic(nil, doing, r)
	}
}

// surviveFor is survive for work done for one window, which alone is told
// what went wrong. Every window used to be: the others had asked for nothing,
// a phone reached through the relay was shown an error for a click made at
// the desk, and a window waiting on an answer of its own -- the Changes
// panel's commit, say -- took the notice for that answer.
func (s *Server) surviveFor(c *controlClient, doing string) {
	if r := recover(); r != nil {
		s.reportPanic(c, doing, r)
	}
}

// reportPanic says that a panic was recovered: its stack to the console and to
// error.log, and what was being done to the window that asked, or to every
// window when none did. The stack went only to the console, which a Flockdeck
// started from a shortcut does not have, and was lost.
func (s *Server) reportPanic(c *controlClient, doing string, r any) {
	stack := debug.Stack()
	fmt.Fprintf(os.Stderr, "flockdeck: panic %s: %v\n%s\n", doing, r, stack)
	text := fmt.Sprintf("Something went wrong %s: %v", doing, r)
	if logPanic(doing, r, stack) {
		text += ". The details are in error.log in Flockdeck's state directory"
	}
	// The panic value can quote what was being read (a transcript, a task), so
	// a window reached through the relay is told the fixed part only.
	remoteText := fmt.Sprintf("Something went wrong %s. The details are on the desktop", doing)
	if c != nil {
		if c.limited() {
			text = remoteText
		}
		c.notify(text, true)
		return
	}
	s.notifyAllOr(text, remoteText, true)
}

// logPanic appends a recovered panic and its stack to error.log in the state
// directory, where a failed start is written too, and reports whether it did.
func logPanic(doing string, r any, stack []byte) bool {
	dir, err := store.Dir()
	if err != nil {
		return false
	}
	f, err := os.OpenFile(filepath.Join(dir, "error.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return false
	}
	_, err = fmt.Fprintf(f, "%s panic %s: %v\n%s\n", time.Now().Format(time.RFC3339), doing, r, stack)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err == nil
}

// notifyAll sends a one-off message to every connected window.
func (s *Server) notifyAll(text string, isErr bool) {
	s.notifyAllOr(text, text, isErr)
}

// notifyAllOr is notifyAll with other words for a window reached through the
// relay, for a notice that quotes something that window may not be sent.
func (s *Server) notifyAllOr(text, remoteText string, isErr bool) {
	data, err := json.Marshal(noticeMsg{Type: "notice", Text: text, Error: isErr})
	if err != nil {
		return
	}
	remoteData, err := json.Marshal(noticeMsg{Type: "notice", Text: remoteText, Error: isErr})
	if err != nil {
		return
	}
	for _, c := range s.clientList() {
		if c.limited() {
			c.send(remoteData)
			continue
		}
		c.send(data)
	}
}

// clientList is the windows connected at this moment, copied out so that
// sending to them does not hold the lock a window connecting or leaving needs.
func (s *Server) clientList() []*controlClient {
	return s.listClients(false)
}

// greetedClients is clientList without the windows still waiting for their
// hello, which is who a snapshot is broadcast to: no state may reach a window
// before its key table (see handleControl). A notice may, as it always could.
func (s *Server) greetedClients() []*controlClient {
	return s.listClients(true)
}

func (s *Server) listClients(greetedOnly bool) []*controlClient {
	s.mu.Lock()
	defer s.mu.Unlock()
	clients := make([]*controlClient, 0, len(s.clients))
	for c, greeted := range s.clients {
		if greeted || !greetedOnly {
			clients = append(clients, c)
		}
	}
	return clients
}

// ---------------------------------------------------------------------------
// Wire types
// ---------------------------------------------------------------------------

type stateMsg struct {
	Type            string              `json:"type"`
	Root            string              `json:"root"`
	ClaudeAvailable bool                `json:"claudeAvailable"`
	ActiveTab       string              `json:"activeTab"`
	Broadcast       bool                `json:"broadcast"`
	Waiting         int                 `json:"waiting"`
	Working         int                 `json:"working"`
	Projects        []projectView       `json:"projects"`
	Tabs            []tabView           `json:"tabs"`
	Panes           map[string]paneView `json:"panes"`
	// Agents is the catalog: which agents there are, which of them this
	// machine could start, and what runs when nobody chooses. It rides on the
	// snapshot rather than being asked for, because the picker is opened from
	// a keystroke and should draw itself in the frame that follows it.
	Agents agentCatalog `json:"agents"`
	// Update is the release that has been downloaded and is waiting for a
	// restart, or nil when there is nothing to apply. It rides on the snapshot
	// so the badge appears without the page having to ask.
	Update *UpdateView `json:"update,omitempty"`
	// Recall says the version this instance is running has been pulled since
	// it was installed, a known problem rather than just an update being
	// available, so the window can show something distinct from the update
	// chip Update rides in on. Nil where nothing has recalled it, or nothing
	// has checked yet.
	Recall *RecallView `json:"recall,omitempty"`
	// Remote is the tunnel to the relay, or nil when this machine is not
	// enrolled for remote access — in which case the window shows nothing
	// about it at all.
	Remote *remoteView `json:"remote,omitempty"`
	// CanSearchConversation says this instance understands the
	// conversationSearch command, so a phone can offer a search button in the
	// chat header. Always true where sent at all; an older desktop that
	// never sends it is exactly the case a phone should hide the button for,
	// rather than send a command that would be silently dropped.
	CanSearchConversation bool `json:"canSearchConversation,omitempty"`
}

// projectView is one open project as the picker and switcher show it.
type projectView struct {
	Root    string `json:"root"`
	Name    string `json:"name"`
	Active  bool   `json:"active"`
	Tabs    int    `json:"tabs"`
	Waiting int    `json:"waiting"`
	Working int    `json:"working"`
	// Activity is the project's aggregate activity, "waiting" or "working"
	// (see workspace.Activity), absent when neither: what its rail tile draws.
	// Waiting and Working are counts of the same panes.
	Activity workspace.Activity `json:"activity,omitempty"`
	// Panes counts every pane in the project, so the agents list, which the
	// window asks for again when this summary moves, follows a split or a
	// closed idle pane as well as a change of status.
	Panes int `json:"panes"`
	// Members lists every repo inside this project, root and display label.
	// A project nobody has grouped still carries one entry, itself, so the
	// switcher always has a member list to show rather than a special case
	// for a project of one.
	Members []repoView `json:"members"`
	// Archived says this project is archived (see workspace.Project); an
	// open project may still be one, since archiving it does not close it.
	Archived bool `json:"archived,omitempty"`
}

// repoView is one repo inside a project, as the switcher's expandable
// member list shows it.
type repoView struct {
	Root string `json:"root"`
	Name string `json:"name"`
}

type tabView struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Focus     string `json:"focus"`
	Zoom      bool   `json:"zoom"`
	Attention bool   `json:"attention"`
	// Activity is the tab's aggregate activity, "waiting" or "working" (see
	// workspace.Activity), and absent when neither: what the strip draws.
	// Attention is the same value for a window that predates it.
	Activity workspace.Activity `json:"activity,omitempty"`
	Root     *nodeView          `json:"root"`
	// Named says the title was chosen by hand, which is when the rename
	// dialog offers to go back to the automatic one.
	Named bool `json:"named,omitempty"`
	// Delegated says Spawn placed an agent's helpers into this tab (see
	// workspace.Tab.Delegated), which is what tells the window a settled
	// multi-pane tab is delegated work safe to roll up into a summary card,
	// rather than an ordinary split a person happens to have left idle.
	Delegated bool `json:"delegated,omitempty"`
}

type nodeView struct {
	ID       string      `json:"id"`
	Pane     string      `json:"pane,omitempty"`
	Dir      string      `json:"dir,omitempty"`
	Weight   float64     `json:"weight"`
	Children []*nodeView `json:"children,omitempty"`
}

type paneView struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Cwd    string `json:"cwd"`
	Branch string `json:"branch"`
	// Project names the pane's own project, and is sent only when that is not
	// the project of the tab the pane is drawn on. The header shows it so that
	// a tab holding agents from two projects says which is which; leaving it
	// out for the ordinary pane keeps the header uncluttered.
	Project string `json:"project,omitempty"`
	// Parent is the pane whose agent started this one with its own `flockdeck
	// spawn` (workspace.Pane.Parent), sent only while that pane is still
	// open -- the same rule agentView.Parent already follows. It is what
	// lets a window group this pane's waiting or settled state under the
	// job it belongs to, rather than showing it as an unrelated pane.
	Parent string `json:"parent,omitempty"`
	// Role is the id of the role the pane was started in, empty for none. It is
	// the id and not the name, so a window looks the name up in the catalog.
	Role   string `json:"role,omitempty"`
	Status string `json:"status"`
	// Activity is what the pane is drawn as doing (workspace.PaneActivity): its
	// status, except that an idle agent with background work still running is
	// working, and an exit with an error is failed. Status is what the session
	// inferred and is unchanged; every mark and count is drawn from Activity.
	Activity workspace.Activity `json:"activity"`
	Detail   string             `json:"detail"`
	// StatusSince is when the current status began, RFC 3339 -- how the phone's
	// chat view times "Working for 3m" without polling: it ticks the gap to now
	// locally rather than asking again every second. Left out for a pane with
	// no session (Sess is nil), which has no status to time either.
	StatusSince string `json:"statusSince,omitempty"`
	// Ask is the question an AskUserQuestion call is putting to the user, and
	// Permission what a permission prompt for any other tool wants to do --
	// built from the same PreToolUse call's own input (see waitingViews), so
	// the phone's chat view can draw a real card without reading the pane's
	// screen. Both are left out for a pane not waiting on either.
	Ask        *askView        `json:"ask,omitempty"`
	Permission *permissionView `json:"permission,omitempty"`
	// DetailsOnDesktop says something this pane is waiting on, or all of what a
	// structured pane has said, was left out of this push because it went to a
	// window reached through the relay. The window says to open the desktop (or
	// the pane's terminal view) for it. Never set for a window on this machine.
	DetailsOnDesktop bool `json:"detailsOnDesktop,omitempty"`
	// Muted says a phone asked not to be pushed to about this pane's waits.
	// It still shows waiting everywhere this view is drawn -- the mute is
	// about the phone's own notifications, not the pane's status. See
	// Pane.Muted.
	Muted bool `json:"muted,omitempty"`
	// Locked says the pane is locked against closing (workspace.Pane.Locked),
	// so its header draws the lock and its close button is disabled.
	Locked bool `json:"locked,omitempty"`
	// Recording says the pane's agent interaction is being written to a
	// transcript (workspace.Pane.Recording), so its header says so.
	Recording bool `json:"recording,omitempty"`
	// Unread is how many messages from other agents or from Flockdeck wait in
	// this pane's inbox unread (workspace.Workspace.Unread). The header draws
	// it for every agent, whether or not it has been told of them, because a
	// notice is not typed into the pane (only a fixed wake line can be, and only
	// where a rule is tested): this count is how the person at the window sees
	// mail waiting for an agent that is idle, or that has no hooks to be told
	// through. Left out at zero.
	Unread int `json:"unread,omitempty"`
	// AutoReview says this pane's PreToolUse calls are put to auto-review
	// approvals before Claude Code would otherwise show its own permission
	// prompt, and AutoApproved counts how many it has let through unasked so
	// far. See Pane.AutoReview and Pane.AutoApproved.
	AutoReview   bool `json:"autoReview,omitempty"`
	AutoApproved int  `json:"autoApproved,omitempty"`
	// Background counts the background work this pane's agent has left
	// running -- a run_in_background command, a background subagent -- as
	// its hooks have said (session.Session.BackgroundTasks). An agent goes
	// idle when its turn ends whatever it left running, so this is what
	// tells "idle, and done" from "idle, with work still going", which is
	// also what keeps the pane from being closed as finished. Left out at
	// zero.
	Background int `json:"background,omitempty"`
	// BackgroundWork is what is known of that work, oldest first and at most
	// maxBackgroundShown of it: see backgroundViews. Left out with the count.
	BackgroundWork []backgroundView `json:"backgroundWork,omitempty"`
	// BackgroundEnded is the work that has lately stopped being counted,
	// with what showed it had ended, for the header to say why the count
	// went down. Left out when there is none.
	BackgroundEnded []backgroundView `json:"backgroundEnded,omitempty"`
	// BackgroundUnverified is how many of the Background counted are
	// unverified, all of them and not only those BackgroundWork lists.
	// Left out at zero.
	BackgroundUnverified int `json:"backgroundUnverified,omitempty"`
	// PeerName is the name another Claude session would use to address this
	// pane, reported by the agent running inside it -- see Pane.PeerName.
	// Empty until reported, which is every pane that never runs `flockdeck
	// peer-name`.
	PeerName string `json:"peerName,omitempty"`
	// Label is what the pane is called for its work (see Pane.Label), cut to
	// team.MaxPaneLabel characters. Empty for a pane with none.
	Label string `json:"label,omitempty"`
	// LabelAuto says Label was made from the pane's task, which a relay window is
	// not sent the start of (relayscrub.go).
	LabelAuto bool `json:"labelAuto,omitempty"`
	// Task is the opening prompt the pane was started with (see Pane.Task),
	// in full. Both Name (the pane's own directory) and a tab's title (see
	// tabView.Title) are cut short -- Name to a bare folder that says nothing
	// about what the pane is doing, and a title to a couple of words that fit
	// the strip -- so this is the one place a pane's own task is ever sent
	// whole. Left out for a shell, and for an agent pane started with no
	// opening prompt at all.
	Task string `json:"task,omitempty"`
	// Structured says the pane's agent is driven over a protocol, so it has no
	// terminal: the old window draws a stub for it and types nothing into it.
	Structured bool `json:"structured,omitempty"`
	// RunsUnasked says the pane's agent runs commands and edits without sending
	// a permission request, so a permission card gates nothing for it. A window
	// shows a standing warning. It is a fact about the agent and is sent to a
	// relay window as it is.
	RunsUnasked bool `json:"runsUnasked,omitempty"`
	// RemoteViewers is the device name of every window reached through the
	// relay that has this pane open right now, in its chat view or its
	// terminal -- so a window at the desk can show that a phone, its own
	// owner's or a colleague's, is also looking at or driving this pane,
	// rather than text appearing in it with nothing saying why. Left out
	// when nobody reached through the relay has it open. See
	// remoteviewers.go.
	RemoteViewers []string `json:"remoteViewers,omitempty"`
	// RemoteInsecure says one of those windows -- a terminal reached through
	// the relay, specifically -- is not end-to-end encrypted: a browser that
	// predates the feature, or one this host's own handshake could not
	// complete. Left out, the zero value, when every remote terminal on this
	// pane is encrypted, or none is open at all. See remoteviewers.go and
	// internal/e2e.
	RemoteInsecure bool `json:"remoteInsecure,omitempty"`
	// Last is this pane's agent's latest reply, trimmed for the phone's
	// inbox row -- left out for a shell, and for an agent pane whose
	// adapter has not seen a reply yet. See preview.go.
	Last *lastReplyView `json:"last,omitempty"`
	// Agent and Model are what the pane is running, drawn in the header beside
	// the branch. Both are left out for a shell, which is running neither.
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
	// Routed names the routing rule that chose the model, RoutedFrom the
	// model the pane would otherwise have run, and Route whether that moved
	// it "down" or "up". All are left out for a model chosen any other way.
	// RoutedFromAgent names the agent RoutedFrom belongs to, and is left out
	// unless routing moved the pane to another agent, not only another model.
	Routed          string `json:"routed,omitempty"`
	RoutedFrom      string `json:"routedFrom,omitempty"`
	RoutedFromAgent string `json:"routedFromAgent,omitempty"`
	Route           string `json:"route,omitempty"`
	Err             string `json:"err,omitempty"`
	// TerminalWayBack is the id of the terminal entry a structured pane that
	// has stopped (it failed to start, needs signing in, or its agent ended)
	// could be restarted as: the restartPane command with Kind "terminal". It
	// is left out for a pane that is running and for an agent that has no
	// terminal entry, which is how a window knows not to offer the button.
	TerminalWayBack string `json:"terminalWayBack,omitempty"`
	// Failed marks a pane whose process exited with an error or was killed,
	// against one that exited cleanly; Err carries the exit code.
	Failed    bool `json:"failed,omitempty"`
	Broadcast bool `json:"broadcast"`
	Cols      int  `json:"cols"`
	Rows      int  `json:"rows"`
	Dirty     int  `json:"dirty"`
	Untracked int  `json:"untracked"`
	Ahead     int  `json:"ahead"`
	Behind    int  `json:"behind"`
	// GitTimedOut says the last read of the pane's checkout gave up before git
	// answered, so the four counts above are the ones read before that and may
	// no longer be true. The header says so instead of showing them.
	GitTimedOut bool `json:"gitTimedOut,omitempty"`
	// Conflicts are the other panes in this pane's repository whose work git
	// would not merge with this pane's, for the chip beside the git marks, at
	// most maxConflictPanes of them, with ConflictsMore the number left out.
	// Left out while the conflict radar is off, which it is until it is turned
	// on in Settings, and while nothing is predicted.
	//
	// These are pane names, branches and file paths, and they go where the rest
	// of this push goes: to every window, including one reached through the
	// relay. The radar is not private from them. No file contents are in it.
	Conflicts     []conflictView `json:"conflicts,omitempty"`
	ConflictsMore int            `json:"conflictsMore,omitempty"`

	// What the pane's process and everything it has spawned are costing the
	// machine. Left out when there is nothing to report -- a pane with no
	// process, or a platform that cannot say -- so that the header shows
	// nothing rather than a figure of zero.
	CPU   float64 `json:"cpu,omitempty"`
	RSS   uint64  `json:"rss,omitempty"`
	Procs int     `json:"procs,omitempty"`

	// Spend is what the pane's agent has spent in its conversation and how
	// near it is to its limits, as far as it has said. Left out for a pane
	// whose agent reports nothing.
	Spend *spend.PaneView `json:"spend,omitempty"`
}

type noticeMsg struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	Error bool   `json:"error"`
	// Kind is "approval" for what is said of a request for the user's answer, which
	// is not the answer to anything else the window is waiting on.
	Kind string `json:"kind,omitempty"`
	// Req is the command's own req, copied back by the commands that answer with
	// one (paneSend), so a window can match a refusal to the send it was for.
	Req string `json:"req,omitempty"`
}

// command is a request from the front end.
type command struct {
	// outsideProjects is set by refuseRemotePaths on a command it let through
	// only for the encrypted control socket's rights. No window can send it.
	outsideProjects bool

	// Challenge is the one actChallenge gave, echoed by a command the encrypted
	// control socket lifts.
	Challenge string `json:"challenge,omitempty"`

	Cmd     string    `json:"cmd"`
	ID      string    `json:"id"`
	Node    string    `json:"node"`
	Root    string    `json:"root"`
	Dir     string    `json:"dir"`
	Kind    string    `json:"kind"`
	Text    string    `json:"text"`
	Path    string    `json:"path"`
	Cols    int       `json:"cols"`
	Rows    int       `json:"rows"`
	Weights []float64 `json:"weights"`
	Submit  bool      `json:"submit"`
	// CardSeq, RequestID and OptionID are permissionAnswer's: the card being
	// answered, the agent's request id on it, and the option chosen, all as the
	// pane's permission card showed them.
	CardSeq   uint64 `json:"cardSeq"`
	RequestID string `json:"requestId"`
	OptionID  string `json:"optionId"`
	// Answers are permissionAnswer's answers to the questions of a question
	// card: {question, selected, other} for each, by position on the card.
	Answers []bridge.Answer `json:"answers"`
	Base    string          `json:"base"`
	Force   bool            `json:"force"`
	Push    bool            `json:"push"`
	// File, Against, Context, IgnoreWhitespace, Side, Line, CommentID, Names,
	// Confirm, Hash, Reviewer, Note, ExpectSha, Offset, Limit, From and To are the fields of the
	// changes contract (docs/changes-api.md, section 2).
	File             string   `json:"file"`
	Against          string   `json:"against"`
	Context          *int     `json:"context"`
	IgnoreWhitespace bool     `json:"ignoreWhitespace"`
	Side             string   `json:"side"`
	Line             int      `json:"line"`
	CommentID        string   `json:"commentId"`
	Names            []string `json:"names"`
	Confirm          bool     `json:"confirm"`
	// RewindToken is the token of the push the structuredRewind or structuredFork
	// was chosen from (structuredrewind.go).
	RewindToken string `json:"rewindToken"`
	// SessionID names the conversation structuredResume moves the pane to (API 1.36).
	SessionID string `json:"sessionId"`
	// RestoreFiles and FilePaths go with structuredRewind (API 1.35): the person
	// confirmed this list of files from structuredRewindFiles, and wants them put
	// back with the conversation.
	RestoreFiles bool     `json:"restoreFiles"`
	FilePaths    []string `json:"filePaths"`
	// FileIDs go with FilePaths, one for each: the id the list showed for the file.
	FileIDs   []string `json:"fileIds"`
	Hash      string   `json:"hash"`
	Reviewer  string   `json:"reviewer"`
	Note      string   `json:"note"`
	ExpectSha string   `json:"expectSha"`
	Offset    int      `json:"offset"`
	Limit     int      `json:"limit"`
	From      int      `json:"from"`
	To        int      `json:"to"`
	// Setting and Value are structuredSet's: the id of the config option (for
	// Kind "config") and the value to give the mode, model or option.
	Setting string `json:"setting"`
	Value   string `json:"value"`
	// Item is the id of a queued prompt, for the structuredQueue commands, and
	// KeepQueue is structuredCancel's: end the turn and leave the queue.
	Item      int  `json:"item"`
	KeepQueue bool `json:"keepQueue"`
	// Thinking is structuredExport's: include the agent's thinking where it is still held.
	Thinking bool `json:"thinking"`
	// AllowShell is paneSend's own: the caller means the text for a shell.
	AllowShell bool `json:"allowShell"`
	// Target names what a drag was dropped on: a pane for movePane and
	// swapPanes, a tab for movePaneToTab, moveTab and mergeTab.
	Target string `json:"target"`
	// Edge is which side of the target a dragged pane landed on.
	Edge  string `json:"edge"`
	Split bool   `json:"split"`
	// Size is the terminal font size for fontSize, a number of lines for
	// scrollback, and a width in pixels for railWidth.
	Size int `json:"size"`
	// UI is the patch for uiPrefs: the keys of the interface's own preferences to
	// set, and null for one to remove (store.Prefs.PatchUI).
	UI map[string]json.RawMessage `json:"ui"`
	// Agent and Model are what the picker chose, carried on newTab, splitPane
	// and spawn. Both empty means "whatever this project runs by default",
	// which is what every keystroke that does not go through the picker sends
	// — so splitting with the default agent stays one keystroke and gains
	// nothing it has to say.
	Agent string `json:"agent"`
	Model string `json:"model"`
	// Relay, Name, Join and Invite are what the remote access dialog turns
	// remote access on with, each the flag of the same name to `flockdeck
	// remote enable`, and each may be empty. remoteMove takes the same, the
	// relay then being the one to move to. Name is also the new name
	// remoteRename gives this machine (Kind "host") or the device ID names.
	Relay  string `json:"relay"`
	Name   string `json:"name"`
	Join   string `json:"join"`
	Invite string `json:"invite"`
	// Files and Omitted are the review panel's list as a commit is asked for
	// from it: the files it showed, and how many more it left out. Stamps are
	// those files' stamps as they were listed. The commit is refused when the
	// tree no longer matches them.
	Files   []string          `json:"files"`
	Omitted int               `json:"omitted"`
	Stamps  map[string]string `json:"stamps"`
	// GitAccept and GitSeen answer a gitWarn: see gitProgramsAccepted.
	GitAccept string `json:"gitAccept"`
	GitSeen   string `json:"gitSeen"`
	// Follow marks a listing the review panel asked for by itself, because
	// the pane counts moved, rather than one somebody opened or refreshed.
	Follow bool `json:"follow"`
	// After, Before and Entry are the chat view's own: a cursor to resume
	// streaming from, an entry id to page backwards from, and an entry id to
	// fetch the full detail of. See conversation.go.
	After  string `json:"after"`
	Before string `json:"before"`
	Entry  string `json:"entry"`
	// Q is conversationSearch's own query: plain text, matched
	// case-insensitively against a pane's whole conversation. See
	// conversation_search.go.
	Q string `json:"q"`
	// MediaType and Data are attachImage's own: a picture's content type as
	// the phone claims it, and its bytes, base64. Name (above) is what the
	// phone calls the file. See imageattach.go.
	MediaType string `json:"mediaType"`
	Data      string `json:"data"`
	// Images is paneSend's own: the pictures sent with the text, each named by
	// the path attachImageResult gave. See imagesend.go.
	Images []imageRef `json:"images"`
	// SHA256 and Purge are the Helpers dialog's own: the archive hash that was
	// shown for an install, and whether an uninstall also deletes the helper's
	// data folder. See helpers_ui.go.
	SHA256 string `json:"sha256"`
	Purge  bool   `json:"purge"`
	// Task and Worktree are startAgent's own: the opening prompt for the agent
	// it starts, and whether it should run in a fresh worktree cut from Root
	// rather than in the project itself. See startAgent.
	Task     string `json:"task"`
	Worktree bool   `json:"worktree"`
	// Role is startAgent's too: the id of the role to start the agent in, as
	// `flockdeck spawn -role` takes it. Its agent and model apply when Agent
	// and Model are both empty. Kind "shell" with a Role is refused.
	Role string `json:"role"`
	// Req is the id the window gave a baton command (makeBaton, saveBaton,
	// startFromBaton, restartWithBaton), repeated in the answer so the window can
	// tell which command it is for.
	Req string `json:"req"`
	// Branch is startFromBaton's own: the branch of the worktree to start the
	// agent in, made for it, or empty to work in the pane's own checkout.
	Branch string `json:"branch"`
	// Muted is mutePane's own: whether the named pane should stop, or resume,
	// being pushed to the phone about. See Workspace.SetPaneMuted.
	Muted bool `json:"muted"`
	// Locked is lockPane's own: whether the named pane should be locked
	// against closing, or unlocked.
	Locked bool `json:"locked"`
	// Recording is recordPane's own: whether the named pane should start, or
	// stop, recording its agent interaction. Confirmed says the window has just
	// shown the user what recording stores and they agreed, which is what
	// lets the first pane be switched on; see Server.recordPane. It is also
	// exportTranscript's, which is always put to the user.
	Recording bool `json:"recording"`
	// Confirmed is also startFromBaton's: the person has ticked that the baton
	// may go to an agent of another company.
	Confirmed bool `json:"confirmed"`
	// AutoReview is autoReview's own: whether the named pane should start, or
	// stop, having its PreToolUse calls put to auto-review approvals. See
	// Workspace.SetPaneAutoReview.
	AutoReview bool `json:"autoReview"`
	// GHNumber, GHTitle, GHBody, GHBase and GHDraft are the GitHub panel's
	// own, for opening and commenting on pull requests and issues through
	// gh: a PR or issue number, a new item's title and body, the branch to
	// merge into, and whether to open it as a draft. GHState filters a
	// listing ("open", "closed", "merged" for pull requests, "all"); empty
	// means gh's own default, open. See internal/server/ghcli.go.
	GHNumber int    `json:"ghNumber"`
	GHTitle  string `json:"ghTitle"`
	GHBody   string `json:"ghBody"`
	GHBase   string `json:"ghBase"`
	GHDraft  bool   `json:"ghDraft"`
	GHState  string `json:"ghState"`
	// Archived is archiveProject's own: whether the named project should be
	// kept, or no longer kept, out of the picker's ordinary lists. See
	// store.SetProjectArchived.
	Archived bool `json:"archived"`
	// Roots is shared by two commands: groupProjects' own use is the open
	// projects, named by any of their own roots, to merge into one (see
	// Workspace.NewGroupFrom); reorderProjects' own use is every project in
	// a list the picker draws, in the order it should be shown in from now
	// on (see store.ReorderProjects). Which one a given command means is
	// decided by cmd.Type, the same as every other field this struct reuses
	// across commands.
	Roots []string `json:"roots"`
	// Watch is setDeviceRole's own: whether a viewer may also watch panes.
	Watch bool `json:"watch,omitempty"`
	// On is setDeviceApprove's own: whether the device ID may approve agent
	// requests from its phone. Absent is off.
	On bool `json:"on,omitempty"`
	// Nonce and V are setDeviceApprove's turn-on: the nonce the host gave this
	// window in answer to approveChallenge, and the wording version the person was
	// shown (approvals_gate.go).
	Nonce string `json:"nonce,omitempty"`
	V     int    `json:"v,omitempty"`
	// State and MsgID are the Team panel's own, with Root naming the project and
	// Req the id the window gave the command, repeated in the answer: MsgID is
	// the message a msgSeen marks or a msgList returns whole. A message names its
	// recipient with Target and is Text. For msgSeen, ID is the pane whose inbox
	// the message is in. See teamui.go.
	State string `json:"state,omitempty"`
	MsgID int    `json:"msgId,omitempty"`
	// Panes are the panes teamClose is asked to close.
	Panes []string `json:"panes,omitempty"`
}

// ---------------------------------------------------------------------------
// Snapshot
// ---------------------------------------------------------------------------

// snapshot builds the full state. It must run on the workspace goroutine.
func (s *Server) snapshot() stateMsg {
	ws := s.ws
	waiting, working := ws.AttentionCount()
	// The git loop reads only the checkouts of the project on screen, so one
	// just brought on screen is read straight away rather than when the loop
	// next comes round, up to fifteen seconds later, with its headers showing
	// whatever was read before it was left.
	if root := ws.ActiveRoot(); root != s.gitShown {
		s.gitShown = root
		s.RefreshGitNow()
	}

	msg := stateMsg{
		Type:                  "state",
		Root:                  ws.ActiveRoot(),
		ClaudeAvailable:       ws.ClaudeAvailable(),
		ActiveTab:             ws.ActiveTabID(),
		Broadcast:             ws.Broadcast,
		Waiting:               waiting,
		Working:               working,
		Agents:                s.catalog(),
		Panes:                 map[string]paneView{},
		Update:                s.Update(),
		Recall:                s.Recall(),
		Remote:                s.remoteSnapshot(),
		CanSearchConversation: true,
	}
	// These are sized rather than grown, and made rather than left nil: the
	// window walks them without checking them first, so an empty one has to
	// arrive as an empty array. Closing a project's last tab leaves no visible
	// tabs at all, and a nil slice would encode as null and take the interface
	// down instead of showing its empty state.
	projects := ws.Projects()
	msg.Projects = make([]projectView, 0, len(projects))
	names := make(map[string]string, len(projects))
	for _, p := range projects {
		names[p.Root] = p.Name
		members := make([]repoView, 0, len(p.Members))
		for _, m := range p.Members {
			members = append(members, repoView{Root: m.Root, Name: m.Name})
		}
		msg.Projects = append(msg.Projects, projectView{
			Root: p.Root, Name: p.Name, Active: p.Active,
			Tabs: p.Tabs, Waiting: p.Waiting, Working: p.Working, Activity: p.Activity, Panes: p.Panes,
			Members:  members,
			Archived: p.Archived,
		})
	}

	// Reading a pane's process tree is the one part of building this that
	// costs anything, so it is left undone while no window is open to read the
	// answer, the same way the branch labels are. The session package takes
	// one reading of the process table every few seconds and shares it between
	// every pane, so this does not get dearer as panes are opened.
	sampleUsage := s.ClientCount() > 0
	spendNow := s.spendAt()
	// Read once for every pane's routing mark rather than once per pane.
	cat := ws.Catalog()

	// Only the active project's tabs are rendered; the rest keep running.
	tabs := ws.VisibleTabs()
	msg.Tabs = make([]tabView, 0, len(tabs))
	// The pane ids of the tab being encoded, reused from one tab to the next.
	// They are collected on the way through the tree rather than asked for
	// separately, since walking it again for them costs a slice per node.
	var ids []string
	for _, t := range tabs {
		ids = ids[:0]
		root := encodeNode(t.Tree, &ids)
		tabActivity := ws.TabActivity(t)
		msg.Tabs = append(msg.Tabs, tabView{
			ID:        t.ID,
			Title:     t.Title,
			Focus:     t.Focus,
			Zoom:      t.Zoom,
			Attention: tabActivity.NeedsAttention(),
			Activity:  tabActivity,
			Named:     t.Named,
			Delegated: t.Delegated,
			Root:      root,
		})
		// Cleaning the tab's directory once rather than once per pane: it is
		// the same answer every time round.
		tabRoot := filepath.Clean(t.Root)
		for _, id := range ids {
			p := ws.Pane(id)
			if p == nil {
				continue
			}
			rt := ws.Runtime(p)
			st, detail := rt.Status()
			pv := paneView{
				ID:           p.ID,
				Kind:         kindName(p.Kind),
				Name:         p.Name,
				Cwd:          p.Cwd,
				Branch:       p.Branch,
				Role:         p.Role,
				Status:       st.String(),
				Activity:     rt.Activity(),
				Detail:       detail,
				Broadcast:    ws.InBroadcast(p.ID),
				Muted:        p.Muted,
				Locked:       p.Locked,
				Recording:    ws.PaneRecording(p.ID),
				Unread:       ws.Unread(p.ID),
				AutoReview:   p.AutoReview,
				AutoApproved: ws.AutoApprovedOf(p),
				PeerName:     ws.PeerNameOf(p),
				Label:        ws.LabelOf(p),
				LabelAuto:    ws.LabelAutoOf(p),
				Task:         p.Task,
				Structured:   rt.Transport() == workspace.TransportStructured,
				RunsUnasked:  rt.Caps().RunsUnasked,
			}
			pv.RemoteViewers = s.remoteViewersFor(p.ID)
			pv.RemoteInsecure = remoteTermViewers.insecure(p.ID)
			if st == session.StatusWaiting {
				on := rt.Waiting()
				pv.Ask, pv.Permission = waitingViews(on.Detail, on.ToolInput)
				if pv.Permission != nil {
					pv.Permission.Options = rt.PermissionOptions(pv.Permission.Tool)
				}
			}
			if pv.Kind != "shell" {
				if r, ok := rt.LastReply(); ok {
					last := lastReplyView{Text: r.Text, TS: r.TS, Kind: r.Kind}
					pv.Last = &last
				}
			}
			pv.Agent, pv.Model = paneAgent(p)
			pv.Routed, pv.RoutedFrom, pv.RoutedFromAgent, pv.Route = paneRoute(cat, p)
			// The common case is a pane of the tab's own project, where the
			// two are the same string and there is nothing to clean or fold.
			if paneRoot := ws.RootOf(p.ID); paneRoot != "" && paneRoot != t.Root &&
				!samePath(filepath.Clean(paneRoot), tabRoot) {
				pv.Project = projectLabel(names, paneRoot)
			}
			// Left out once the parent has closed, the same rule
			// agentView.Parent already follows, so a window never groups a
			// pane under a job that no longer exists.
			if p.Parent != "" && ws.Pane(p.Parent) != nil {
				pv.Parent = p.Parent
			}
			if p.Err != nil {
				pv.Err = p.Err.Error()
			}
			pv.TerminalWayBack = ws.TerminalWayBack(p)
			// An exit with an error is told apart from a clean one, as a
			// pane whose last turn ended in one is (outcomeOf's "failed").
			if why, failed := p.Failed(); failed {
				pv.Failed = true
				pv.Err = "The process ended: " + why + "."
			}
			// Nothing is left running once the process has gone, whatever was
			// last counted.
			if bg := rt.Background(); bg.Tasks > 0 || len(bg.Running) > 0 || len(bg.Ended) > 0 {
				pv.Background = bg.Tasks
				pv.BackgroundWork = backgroundViews(bg.Running)
				pv.BackgroundEnded = backgroundEndedViews(bg.Ended)
				pv.BackgroundUnverified = bg.Tasks - bg.Verified
			}
			if p.Sess != nil {
				pv.Cols, pv.Rows = p.Sess.Size()
				if sampleUsage {
					pv.CPU, pv.RSS, pv.Procs = shownUsage(usageOf(p.Sess))
				}
			}
			if at := rt.StatusSince(); !at.IsZero() {
				pv.StatusSince = at.Format(time.RFC3339)
			}
			pv.Dirty, pv.Untracked = p.Git.Dirty, p.Git.Untracked
			pv.Ahead, pv.Behind = p.Git.Ahead, p.Git.Behind
			pv.GitTimedOut = p.GitTimedOut
			pv.Conflicts, pv.ConflictsMore = conflictViews(ws, p)
			pv.Spend = s.paneSpend(p.ID, rt, spendNow)
			msg.Panes[p.ID] = pv
		}
	}
	return msg
}

// conflictView is one pane the conflict radar says this one conflicts with.
// Names, branches and paths ride the push, to every window and through the
// relay to a remote one; file contents never do.
type conflictView struct {
	// ID, Name and Branch are the other pane's.
	ID     string `json:"id"`
	Name   string `json:"name"`
	Branch string `json:"branch,omitempty"`
	// Paths are the files git stops on, at most maxConflictPaths of them, and
	// More is how many more there were.
	Paths []string `json:"paths"`
	More  int      `json:"more,omitempty"`
}

// maxConflictPaths bounds the files listed for one pair, and maxConflictPanes
// the panes listed for one. A push goes to every window about every pane, and
// the chip has room for a handful.
const (
	maxConflictPaths = 20
	maxConflictPanes = 5
)

// conflictViews is what a pane is told of its conflicts, and how many more
// there were than it is told. A pane that has since closed is left out.
func conflictViews(ws *workspace.Workspace, p *workspace.Pane) (views []conflictView, more int) {
	for _, c := range p.Conflicts {
		other := ws.Pane(c.With)
		if other == nil {
			continue
		}
		if len(views) == maxConflictPanes {
			more++
			continue
		}
		v := conflictView{ID: other.ID, Name: other.Name, Branch: other.Branch, Paths: c.Paths}
		if len(v.Paths) > maxConflictPaths {
			v.More = len(v.Paths) - maxConflictPaths
			v.Paths = v.Paths[:maxConflictPaths]
		}
		views = append(views, v)
	}
	return views, more
}

// projectLabel names a project the way the project switcher does, given the
// names the open projects go by, falling back to its folder's name.
//
// The switcher's names tell two checkouts called the same thing apart, and a
// pane's own project is shown exactly where that matters: on a tab holding
// agents from two projects, and in the list of every agent there is. Naming
// both "app" there left nothing to tell them apart by.
func projectLabel(names map[string]string, root string) string {
	if n := names[root]; n != "" {
		return n
	}
	return filepath.Base(root)
}

// usageOf reads what a pane's process tree is costing the machine. It is a
// variable so a test can hold the figures still, which the real ones never are.
var usageOf = (*session.Session).Usage

// shownUsage rounds a pane's usage to the precision the window draws it at: a
// whole percent of a processor, and memory to the three significant figures
// the window's formatBytes writes it in.
//
// The process table is read afresh every few seconds, and the raw figures come
// out different every time — the processor share is a smoothed average and the
// memory a count of bytes — so sent as they stood they made every snapshot a
// new one. Each of those was a broadcast to every window, and a parse and a
// re-render there, of a header that then drew exactly what it drew before.
func shownUsage(u session.Usage) (cpu float64, rss uint64, procs int) {
	unit := uint64(1)
	for unit < 1<<40 && u.RSSBytes >= unit*1024 {
		unit *= 1024
	}
	v := float64(u.RSSBytes) / float64(unit)
	if unit > 1 && v < 100 {
		v = math.Round(v*10) / 10
	} else {
		v = math.Round(v)
	}
	return math.Round(u.CPUPercent), uint64(v * float64(unit)), u.Procs
}

// encodeNode turns a layout tree into what the window lays out, appending the
// id of every pane it holds to panes on the way through, in tree order.
func encodeNode(n *layout.Node, panes *[]string) *nodeView {
	if n == nil {
		return nil
	}
	// A weight that is not a usable number is replaced rather than passed on,
	// with the same test the layout applies to one arriving from a drag. Zero
	// is what a layout written before weights were recorded reads back as, and
	// a pane laid out with no width at all is worse than one given an even
	// share. A NaN or an infinity is worse again, and in a way that has nothing
	// to do with the layout: encoding/json will not write one, so the whole
	// state message fails to encode and every window stops being updated —
	// silently, for good, with no way back but restarting.
	w := n.Weight
	if w <= 0 || math.IsNaN(w) || math.IsInf(w, 0) {
		w = 1
	}
	out := &nodeView{ID: n.ID, Weight: w}
	if n.IsLeaf() {
		out.Pane = n.Pane
		if n.Pane != "" {
			*panes = append(*panes, n.Pane)
		}
		return out
	}
	out.Dir = "v"
	if n.Dir == layout.Horizontal {
		out.Dir = "h"
	}
	out.Children = make([]*nodeView, 0, len(n.Children))
	for _, c := range n.Children {
		out.Children = append(out.Children, encodeNode(c, panes))
	}
	return out
}

// kindName is what a pane is on the wire. A pane is an agent or a shell:
// which agent it is travels beside this rather than in it, so that a second
// agent is a row in the catalog rather than a third kind of pane.
func kindName(k session.Kind) string {
	if k == session.KindShell {
		return "shell"
	}
	return "agent"
}

// parseKind reads one back. Anything that is not "shell" is an agent pane.
func parseKind(s string) session.Kind {
	if s == "shell" {
		return session.KindShell
	}
	return session.KindAgent
}

func parseDir(s string) layout.Dir {
	if s == "v" {
		return layout.Vertical
	}
	return layout.Horizontal
}

// parseEdge reads which side of a pane a drag was dropped on. An unknown edge
// is treated as the right-hand one, which is where a plain split would go.
func parseEdge(s string) layout.Edge {
	switch s {
	case "left":
		return layout.EdgeLeft
	case "top":
		return layout.EdgeTop
	case "bottom":
		return layout.EdgeBottom
	default:
		return layout.EdgeRight
	}
}

// parseDirection reads a keyboard movement direction.
func parseDirection(s string) layout.Direction {
	switch s {
	case "left":
		return layout.Left
	case "up":
		return layout.Up
	case "down":
		return layout.Down
	default:
		return layout.Right
	}
}

// broadcastState pushes the current state to every connected window, unless
// that state is the one they were last sent.
//
// Wake fires on every chunk of output an agent produces, so with a few agents
// talking this runs many times a second. Almost none of those bursts change
// anything the window draws: the snapshot carries statuses, names and counts,
// not terminal output. Re-sending an identical one costs a frame per window
// and, on the far side, a parse and a full re-render of the tab bar, every
// pane header and the summary. Comparing the encoded bytes is far cheaper
// than either.
//
// Skipping the send cannot leave a window behind, because lastState either
// describes what every window holds or is empty. It is set only here, by the
// broadcast that put it in front of all of them at once, and it is emptied
// whenever a window connects — which is what covers the gap where no window
// was open and nothing was broadcast, and the window that then arrived was
// handed a snapshot of its own that this never saw.
func (s *Server) broadcastState() {
	// Nobody to tell. A detached run sits like this for hours while the agents
	// carry on producing output, and every chunk of it wakes the server:
	// building a snapshot and encoding it for no window at all is the one part
	// of that work that buys nothing at any point. The git loop stands down
	// for the same reason.
	if s.ClientCount() == 0 {
		return
	}
	s.do(func() {
		// A Team panel that is open is kept current whether or not the state it
		// shares the push with changed: a task or a message does not show in it.
		s.pushTeam()
		s.pushGraph()
		s.pushRelayTeams()
		s.pushStructured()
		s.pushStructuredConversations()
		snap := s.snapshot()
		data, err := json.Marshal(snap)
		if err != nil {
			return
		}
		if bytes.Equal(data, s.lastState) {
			return
		}
		s.lastState = data
		for _, c := range s.greetedClients() {
			s.sendSnapshotTo(c, snap, data)
		}
	})
}

// ---------------------------------------------------------------------------
// Control connection
// ---------------------------------------------------------------------------

type controlClient struct {
	conn *websocket.Conn
	out  chan []byte

	// remote marks a window reached through the relay, and device is which
	// paired device it is on, as the relay reported it.
	remote bool
	device string
	// sealed is set on a connection of /ws/sealed. Its messages are written to the
	// device through it, never to a socket of this struct's own, and remote is
	// set as well, so every refusal that holds for a window reached through the
	// relay holds here unless liftsRelayRefusal says otherwise.
	sealed *sealedLink
	// enc is set on a connection of /ws/control-e2e: every message to and from
	// the socket is sealed, and goes only while its gate holds. remote is set
	// as well; limited says which refusals of a relay window hold.
	enc *controlE2E
	// deskOrigin marks a window the relay says is the full interface on this
	// host's own desk origin, the only one offered /ws/control-e2e.
	deskOrigin bool
	// artifactsTold is what the window has been told about artifacts: 0 not
	// yet, else artifactsTellYes or artifactsTellNo.
	artifactsTold atomic.Int32
	// api is the version the window said it was built for in its clientHello,
	// nil until it has (apiversion.go).
	api atomic.Pointer[apiVersion]
	// accessOf says what the desk allows this window, looked up each time it is
	// asked rather than kept: the desk can change it while the socket is open.
	// Nil for a window on this machine, which is not a device and is not limited.
	accessOf func() store.DeviceAccess
	// lastViewerState is the cut-down snapshot a viewer was last sent, so an
	// unchanged one is not sent again. See sendSnapshotTo; belongs to the
	// workspace goroutine.
	lastViewerState []byte
	// teamRoot is the project the window's Team panel is open on, empty while it
	// is not, and teamSent the picture it was last sent so an unchanged one is
	// not sent again. Both belong to the workspace goroutine.
	teamRoot string
	teamSent []byte
	// graphRoot and graphSent are the same for the graph view (see
	// teamgraph.go), which is subscribed to apart from the Team panel.
	graphRoot string
	graphSent []byte
	// changes is the window's team-wide changes watch (changes_team.go); it
	// belongs to the workspace goroutine.
	changes *changesWatcher
	// changesBusy has a bit for each read of the changes view this window has
	// running (changesBusySnapshot, changesBusyPage); a second of the same kind is
	// refused as busy.
	changesBusy atomic.Uint32
	// relayTeamsSent is the relay form of the teams this window was last sent,
	// so an unchanged one is not sent again.
	relayTeamsSent []byte
	// structID is the structured pane the window watches (see structured.go), and
	// structSent the message it was last sent. Both belong to the workspace
	// goroutine.
	structID   string
	structSent []byte

	// page marks a connection that opened with an Origin header, as a browser or
	// a webview always does and a command-line client does not. Only such a
	// connection is asked to approve a baton; see approval.go for what that does and
	// does not stop.
	page bool

	// pending is the newest snapshot not yet written, held apart from out
	// because snapshots supersede one another. See sendState.
	mu      sync.Mutex
	pending []byte
	ready   chan struct{}

	// startAgentLimit and attachImageLimit bound how often this window can
	// start an agent or attach a picture -- see rateLimiter. Each spends real
	// resources (a process and a worktree; a decode and a disk write), and
	// there was nothing here to stop a window
	// asking for either as fast as it can send frames.
	startAgentLimit  rateLimiter
	attachImageLimit rateLimiter
	// sendImagesLimit bounds paneSend calls that name pictures: each reads up to
	// 20 MB from disk.
	sendImagesLimit rateLimiter
	filesLimit      rateLimiter

	// gone is set once the window has disconnected and been forgotten by the
	// conversation hub (see conversationHub.dropClient), so that a chat open
	// still being answered does not put it back as a watcher afterwards.
	gone atomic.Bool
}

// rateLimiter is a sliding-window limit on how often something may happen:
// at most limit calls within window are let through, per instance. The zero
// value is ready to use.
type rateLimiter struct {
	mu    sync.Mutex
	times []time.Time
	// now is the clock, time.Now when nil. A test sets it so a burst of
	// calls lands inside the window however slowly the machine runs them.
	now func() time.Time
}

// allow reports whether another call may go ahead now, and records it if so.
func (r *rateLimiter) allow(limit int, window time.Duration) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if r.now != nil {
		now = r.now()
	}
	cutoff := now.Add(-window)
	kept := r.times[:0]
	for _, t := range r.times {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	r.times = kept
	if len(r.times) >= limit {
		return false
	}
	r.times = append(r.times, now)
	return true
}

// send queues a one-off message, dropping it if the window cannot keep up. A
// viewer is sent only the types viewerMessageTypes allows it.
func (c *controlClient) send(data []byte) {
	if !c.mayReceive(data) {
		return
	}
	c.putMessage(data)
}

// trySend is send that says whether the message was queued: false for a window
// whose queue is full. A window that may not have the message is not a failure.
func (c *controlClient) trySend(data []byte) bool {
	if !c.mayReceive(data) {
		return true
	}
	select {
	case c.out <- data:
		return true
	default:
		return false
	}
}

// putMessage queues a message without asking whether this window may have it.
func (c *controlClient) putMessage(data []byte) {
	select {
	case c.out <- data:
	default:
	}
}

// sendState queues a snapshot, replacing any earlier one still waiting.
//
// A window that has fallen behind — busy rendering, or on a socket that has
// stopped draining — used to have its newest snapshot dropped once the queue
// filled, and would then sit showing state that had since changed. It was
// covered up by the flood of identical snapshots that followed, one of which
// would eventually get through; now that an unchanged snapshot is not sent
// again, nothing would correct it until the next real change. Keeping the
// newest one aside instead means a slow window skips the snapshots it missed
// and lands on the current one, which is all it ever wanted, and leaves the
// queue for the notices, which do not supersede each other and must not be
// pushed out by a burst of state.
func (c *controlClient) sendState(data []byte) {
	// The full snapshot is for a window that may have it. A viewer is handed a
	// cut-down one by sendSnapshotTo, so this refuses it anything else.
	if c.accessOf != nil && c.accessOf().EffectiveRole() != store.RoleFull {
		return
	}
	c.putState(data)
}

// putState is sendState without the check, for a snapshot already made fit for
// this window.
func (c *controlClient) putState(data []byte) {
	c.mu.Lock()
	c.pending = data
	c.mu.Unlock()
	select {
	case c.ready <- struct{}{}:
	default:
	}
}

// takeState removes the waiting snapshot, if there still is one.
func (c *controlClient) takeState() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	data := c.pending
	c.pending = nil
	return data
}

func (s *Server) handleControl(w http.ResponseWriter, r *http.Request) {
	if !s.authorised(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	// No origin patterns, for the reason the terminal socket has none: the
	// page opening this must have come from this server's own address, or
	// through the relay from the relay's. This socket used to admit any page
	// on 127.0.0.1 or localhost, whatever its port -- and cookies take no
	// notice of the port, so the user's own dev server, or anything that could
	// be made to serve a page from one, had the token attached for it and
	// could send any command a window can: prompt every agent, open a shell.
	isRemote := fromRemote(r)
	// A window through the relay is often a phone on a metered link, and what
	// it is sent is mostly the same snapshot over and over with a word or two
	// changed: about 5.6 KB for six panes, which deflates to 58 bytes once the
	// last one is in the compressor's window. So it is compressed, if the
	// browser offers to be. A window on this machine is sent the same over
	// loopback, where compressing it buys nothing.
	var opts *websocket.AcceptOptions
	if isRemote {
		opts = &websocket.AcceptOptions{CompressionMode: websocket.CompressionContextTakeover}
	}
	conn, err := websocket.Accept(w, r, opts)
	if err != nil {
		return
	}
	conn.SetReadLimit(1 << 20)

	c := &controlClient{
		conn:   conn,
		out:    make(chan []byte, 64),
		ready:  make(chan struct{}, 1),
		remote: isRemote,
		page:   r.Header.Get("Origin") != "",
	}
	if isRemote {
		c.device = r.Header.Get("Flockdeck-Remote-Device")
		c.deskOrigin = r.Header.Get("Flockdeck-Remote-Origin") == "desk"
		c.accessOf = func() store.DeviceAccess { return s.deviceAccess(c.device) }
	}
	s.serveControl(context.Background(), conn, c)
}

// serveControl runs a control connection that has been admitted, over
// /ws/control or /ws/control-e2e, until it ends. parent bounds its life.
func (s *Server) serveControl(parent context.Context, conn *websocket.Conn, c *controlClient) {
	isRemote := c.remote
	// The window counts from the moment its socket opens: whether the last
	// window has gone is decided by counting them, and a page being reloaded
	// while the workspace is busy -- opening a project, say -- would otherwise
	// look like nobody there at all. It is sent no state until its hello.
	//
	// connWG.Add happens in this same critical section, guarded by the same
	// check: sync.WaitGroup's own rules make Add(positive) a race with a Wait
	// that could be observing zero concurrently, and Close closes s.closed
	// before it ever calls Wait (see Close) -- so taking s.mu here, seeing
	// s.closed open, and adding before releasing it is what guarantees Close
	// never calls Wait while a connection that has passed this point, but not
	// yet reached its own Add, is still on its way in.
	s.mu.Lock()
	select {
	case <-s.closed:
		s.mu.Unlock()
		_ = conn.CloseNow()
		return
	default:
	}
	s.connWG.Add(1)
	s.clients[c] = false
	s.mu.Unlock()
	defer s.connWG.Done()
	// The git summaries are only kept current while somebody is looking, so
	// this window's arrival is what makes them current again.
	s.RefreshGitNow()

	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	// The desk changing what this device may do ends the socket, and the window
	// reconnects into the new role (see setDeviceRole).
	if isRemote {
		defer s.sockets.add(c.device, cancel)()
	}
	// http.Shutdown does not touch a hijacked connection, so a closing server
	// would otherwise leave this one open with its two goroutines parked on it
	// for ever. Tie the connection's lifetime to the server's.
	s.connWG.Add(1)
	go func() {
		defer s.connWG.Done()
		select {
		case <-s.closed:
			cancel()
		case <-ctx.Done():
		}
	}()
	s.connWG.Add(1)
	go func() {
		defer s.connWG.Done()
		c.writeLoop(ctx)
	}()
	// Pinged as a terminal socket is (see keepalive). A window that went away
	// without closing -- a laptop shut, a phone gone out of signal while the
	// relay holds its end -- is otherwise found out only when a write to it
	// times out, and with the agents quiet nothing is written: it went on
	// being counted, among the windows through the relay the desk is shown,
	// for as long as the instance ran.
	//
	// Its gauge counts nothing: the control socket's own writes are small and
	// go out through writeLoop, so no frame of its is ever long enough on the
	// way for a ping to have to wait behind it, and it is pinged on every
	// interval, as a terminal socket was before gauges.
	s.connWG.Add(1)
	go func() {
		defer s.connWG.Done()
		keepalive(ctx, cancel, conn, new(writeGauge), s.pingInterval, s.pingTimeout)
	}()

	// The key table and the preferences come first: the palette and the
	// first-run hints are drawn from them, and both are wanted before the
	// first keystroke. The state follows so the window can render.
	s.do(func() {
		s.sendHello(c)
		// The window is sent the state only from now, with its hello queued
		// ahead of any snapshot. Every broadcast is made on this goroutine,
		// so none can reach it first. Sent them from the moment
		// its socket opened, it was handed the snapshot of a broadcast
		// already queued here before its hello was even queued -- one
		// connection in a few dozen, whenever git or an agent had just
		// changed something.
		//
		// A window that has gone again while this waited its turn is no
		// longer on the list, and is not put back on it.
		s.mu.Lock()
		if _, ok := s.clients[c]; ok {
			s.clients[c] = true
		}
		s.mu.Unlock()
		snap := s.snapshot()
		data, err := json.Marshal(snap)
		if err == nil {
			s.sendSnapshotTo(c, snap, data)
		}
		// A window through the relay is sent the relay form of the teams as it
		// comes in, and kept current from the pushes after.
		s.sendRelayTeamsTo(c)
		// lastState has to go on describing what every window holds. Nothing
		// was broadcast while there were no windows, so the state may since
		// have moved away and come back to it; comparing against it would then
		// skip a change this window has not been told about. A window that is
		// the only one holds exactly what it was just handed, though, and so
		// does every window when that is what they were last sent. Forgetting
		// it there as well sent the next wake's identical snapshot again, which
		// is the very send lastState is kept to spare.
		switch {
		case err == nil && s.ClientCount() == 1:
			s.lastState = data
		case err == nil && bytes.Equal(data, s.lastState):
		default:
			s.lastState = nil
		}
	})
	// After the hello is handed over, so this window is still sent its key
	// table first.
	s.viewersChanged(c)

	defer func() {
		s.mu.Lock()
		delete(s.clients, c)
		s.approveAsk.dropWindow(c)
		s.controlAsk.dropWindow(c)
		s.mu.Unlock()
		// A window that has gone is watching no pane's conversation either.
		s.convos.dropClient(c)
		s.do(c.stopChangesWatch)
		// A window that has gone reports no more input from here.
		s.setDeskUsed(c, false)
		cancel()
		_ = conn.CloseNow()
		s.viewersChanged(c)
		// Only the windows on this machine count towards the last one going:
		// see LocalClientCount for why a remote window neither keeps the
		// application alive nor ends it.
		if !c.remote && s.LocalClientCount() == 0 && s.OnLastClientGone != nil {
			s.OnLastClientGone()
		}
	}()

	for {
		var data []byte
		var err error
		if c.enc != nil {
			data, err = c.enc.read(ctx)
		} else {
			_, data, err = conn.Read(ctx)
		}
		if err != nil {
			return
		}
		var cmd command
		if json.Unmarshal(data, &cmd) != nil {
			continue
		}
		if cmd.Cmd == "" {
			if typ := messageType(data); clientFrames[typ] != "" {
				s.clientFrame(c, typ, data)
				continue
			}
		}
		s.guardFor(c, "handling "+cmdName(cmd.Cmd), func() { s.handleCommand(c, cmd) })
	}
}

// viewersChanged has the windows told that one reached through the relay has
// come or gone. The desk shows how many there are -- somebody may be typing --
// and a phone arriving or leaving changes nothing else a snapshot carries, so
// with the agents quiet the count waited for the next unrelated change.
func (s *Server) viewersChanged(c *controlClient) {
	if c.remote {
		s.Wake()
	}
}

func (c *controlClient) writeLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case data := <-c.out:
			if !c.write(ctx, data) {
				return
			}
		case <-c.ready:
			// Whatever was queued before this snapshot was handed over goes
			// out before it. That is what puts the key table and the
			// preferences in front of the first state, which the palette and
			// the first-run hints are drawn from, and it keeps a notice — the
			// only place a refused worktree or a failed commit is reported —
			// from waiting behind the write of a snapshot that a newer one may
			// supersede anyway. Neither arrives continuously, so the state
			// cannot be starved by them.
			if !c.drainQueue(ctx) {
				return
			}
			if data := c.takeState(); data != nil && !c.write(ctx, data) {
				return
			}
		}
	}
}

// drainQueue writes everything already waiting in the queue, and reports
// whether the connection is still usable.
func (c *controlClient) drainQueue(ctx context.Context) bool {
	for {
		select {
		case data := <-c.out:
			if !c.write(ctx, data) {
				return false
			}
		default:
			return true
		}
	}
}

// write sends one message and reports whether the connection is still usable.
func (c *controlClient) write(ctx context.Context, data []byte) bool {
	if c.sealed != nil {
		return c.sealed.write(ctx, data)
	}
	// The one place every message to this window passes, so the one place a
	// relay window's messages are scrubbed (relayscrub.go). A verified device
	// on the encrypted socket is sent what a window on this machine is
	// (e2e_desk.go).
	if c.limited() {
		if data = scrubForRemote(data); data == nil {
			return true
		}
	}
	writeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if c.enc != nil {
		return c.enc.write(writeCtx, data)
	}
	return c.conn.Write(writeCtx, websocket.MessageText, data) == nil
}

// sendJSON encodes a message to a single window.
func (c *controlClient) sendJSON(v any) {
	if data, err := json.Marshal(v); err == nil {
		c.send(data)
	}
}

// notify sends a one-off message to a single window.
func (c *controlClient) notify(text string, isErr bool) {
	if data, err := json.Marshal(noticeMsg{Type: "notice", Text: text, Error: isErr}); err == nil {
		c.send(data)
	}
}

// notifyReq is notify for the answer to a command that carried a req.
func (c *controlClient) notifyReq(text string, isErr bool, req string) {
	if data, err := json.Marshal(noticeMsg{Type: "notice", Text: text, Error: isErr, Req: req}); err == nil {
		c.send(data)
	}
}

// ---------------------------------------------------------------------------
// Commands
// ---------------------------------------------------------------------------

// saveProjectMeta runs a write to the recent list's display settings and, if
// it worked, reloads the workspace's cached copy. It is called on the
// workspace goroutine, so one window's write and reload cannot interleave
// with another's.
func (s *Server) saveProjectMeta(write func() error) error {
	if err := write(); err != nil {
		return err
	}
	s.ws.ReloadProjectMeta()
	return nil
}

// knownProject refuses a root that is neither open nor in the recent list.
// Renaming or archiving one would add an entry stamped as just used, and a
// window or paired phone sending many made-up roots pushed the real projects
// out of the capped list. It is called on the workspace goroutine.
func (s *Server) knownProject(root string) error {
	if _, open := s.ws.OpenRootFor(root); open {
		return nil
	}
	list, err := store.Recents()
	if err != nil {
		return err
	}
	key := store.MetaKey(root)
	for _, p := range list {
		if store.MetaKey(p.Root) == key {
			return nil
		}
	}
	return fmt.Errorf("%s is not a project Flockdeck knows", root)
}

// handleCommand applies a request from a window. Everything that touches the
// workspace runs on its owner goroutine; anything slow (git) is done outside.
func (s *Server) handleCommand(c *controlClient, cmd command) {
	// A viewer's commands are refused before anything below looks at them.
	if !s.allowCommand(c, cmd.Cmd) {
		c.refuseViewer(cmd.Req)
		return
	}
	// A command this server has no handler for is told so. A viewer was refused
	// above, as for every command it may not send, and is not told which exist.
	if c.refuseUnknown(cmd.Cmd) {
		return
	}
	// The plain relay socket is refused what only the encrypted ones carry
	// (encrypted_only.go).
	if c.refusePlainRelay(cmd) {
		return
	}
	// No conversation text goes to a window reached through the relay until
	// the scrub task is done (relayscrub.go).
	if c.refuseRemoteText(cmd) {
		return
	}
	// A folder a window reached through the relay names has to be part of a
	// project Flockdeck knows, or browse's limit is undone by any command that
	// opens or acts in another one (remote_paths.go).
	if s.refuseRemotePaths(c, &cmd) {
		return
	}
	// What the encrypted control socket lifts is admitted here, once
	// (control_e2e_act.go).
	if !s.admitE2E(c, cmd) {
		return
	}
	switch cmd.Cmd {
	case "actChallenge":
		s.sendActChallenge(c, cmd)
		return
	case "setDeviceRole":
		s.setDeviceRole(c, cmd)
		return
	case "setDeviceApprove":
		s.setDeviceApprove(c, cmd)
		return
	case "setDeviceControl":
		s.setDeviceControl(c, cmd)
		return
	case "setApprovalsOff":
		s.setApprovalsOff(c, cmd)
		return
	case "approveChallenge":
		s.askApprove(c, cmd)
		return
	case "deskConfirmAnswer":
		s.answerDeskConfirm(c, cmd)
		return
	case "teamSnapshot", "teamWatch", "teamUnwatch", "msgList", "msgSend", "msgSeen", "teamClose":
		s.teamCommand(c, cmd)
		return
	case "graphSnapshot", "graphWatch", "graphUnwatch":
		s.graphCommand(c, cmd)
		return
	case "changesWatch", "changesUnwatch", "changesSnapshot", "filesPage", "diffHunks", "diffContext", "commentAdd", "commentResolve", "commentReopen", "runChecks", "confirmChecks", "requestReview", "submitReview", "approveMerge", "unapproveMerge", "mergeBranch":
		s.changesCommand(c, cmd)
		return
	case "structuredSnapshot", "structuredWatch", "structuredUnwatch", "structuredCancel", "structuredSet", "structuredFiles", "structuredQueueEdit", "structuredQueueRemove", "structuredQueueClear", "structuredQueueSendNow", "structuredExport", "structuredInfo", "structuredRules", "structuredRuleRevoke", "structuredSignIn", "structuredSignInCancel", "structuredShellRun", "structuredShellStop", "structuredShellRemove", "structuredShellSend", "structuredRewind", "structuredFork", "structuredRewindFiles", "structuredSessions", "structuredResume", "structuredNewConversation":
		s.structuredCommand(c, cmd)
		return
	case "worktrees":
		s.listWorktrees(c, cmd.Root)
		return
	case "worktreeAdd":
		// Root names which repo the worktree is made in, for a project
		// spanning more than one; empty means the active project's own, as
		// it always has for a project of one.
		s.addWorktree(c, cmd.Root, cmd.Text, cmd.Base, cmd.Path)
		return
	case "worktreeRemove":
		s.removeWorktree(c, cmd.Root, cmd.Path, cmd.Force)
		return
	case "worktreePrune":
		s.pruneWorktrees(c, cmd.Root)
		return
	case "browse":
		s.browse(c, cmd.Path, cmd.Req)
		return
	case "startAgent":
		s.startAgent(c, cmd)
		return
	case "makeBaton":
		s.makeBaton(c, cmd.ID, cmd.Req)
		return
	case "saveBaton", "startFromBaton", "restartWithBaton":
		s.batonCommand(c, cmd)
		return
	case "approveBaton":
		s.approveBaton(c, cmd.Text)
		return
	case "setRouting":
		s.setRouting(c, cmd)
		return
	case "clearRoutingLog":
		s.clearRoutingLog(c)
		return
	case "agents":
		s.listAgents(c)
		return
	case "keys":
		s.listKeys(c)
		return
	case "keySet":
		s.setKey(c, cmd.ID, cmd.Text)
		return
	case "keyClear":
		s.clearKey(c, cmd.ID)
		return
	case "refreshAgents":
		s.refreshAgents()
		return
	case "setAgentDefault":
		s.applyAgentDefault(c, cmd)
		return
	case "revealPane":
		s.revealPane(c, cmd.Root, cmd.Node, cmd.ID)
		return
	case "changes":
		s.listChanges(c, cmd.Path, cmd.Follow)
		return
	case "diff":
		s.showDiff(c, cmd.Path, cmd.Text)
		return
	case "commit":
		if s.gitAskedOfDesk(c, cmd) {
			return
		}
		s.commitChanges(c, cmd.Path, cmd.Text, cmd.Push, cmd.Files, cmd.Stamps, cmd.Omitted, gitAnswer{cmd.GitAccept, cmd.GitSeen})
		return
	case "gitPush":
		if s.gitAskedOfDesk(c, cmd) {
			return
		}
		s.runRemote(c, "push", cmd.Path, gitAnswer{cmd.GitAccept, cmd.GitSeen})
		return
	case "gitPull":
		if s.gitAskedOfDesk(c, cmd) {
			return
		}
		s.runRemote(c, "pull", cmd.Path, gitAnswer{cmd.GitAccept, cmd.GitSeen})
		return
	case "gitFetch":
		s.runRemote(c, "fetch", cmd.Path, gitAnswer{cmd.GitAccept, cmd.GitSeen})
		return
	case "ghStatus":
		s.ghStatus(c, cmd.Path)
		return
	case "ghInstall":
		s.ghInstall(c)
		return
	case "ghLogin":
		s.ghLogin(c)
		return
	case "ghLoginCancel":
		s.ghLoginCancel(c)
		return
	case "ghLogout":
		s.ghLogout(c, cmd.Path)
		return
	case "ghPRs":
		s.ghPRs(c, cmd.Path, cmd.GHState)
		return
	case "ghPR":
		s.ghPR(c, cmd.Path, cmd.GHNumber)
		return
	case "ghPRCreate":
		s.ghPRCreate(c, cmd.Path, cmd.GHTitle, cmd.GHBody, cmd.GHBase, cmd.GHDraft)
		return
	case "ghPRComment":
		if s.gitAskedOfDesk(c, cmd) {
			return
		}
		s.ghPRComment(c, cmd.Path, cmd.GHNumber, cmd.GHBody)
		return
	case "ghIssues":
		s.ghIssues(c, cmd.Path, cmd.GHState)
		return
	case "ghIssue":
		s.ghIssue(c, cmd.Path, cmd.GHNumber)
		return
	case "ghIssueCreate":
		s.ghIssueCreate(c, cmd.Path, cmd.GHTitle, cmd.GHBody)
		return
	case "ghIssueComment":
		if s.gitAskedOfDesk(c, cmd) {
			return
		}
		s.ghIssueComment(c, cmd.Path, cmd.GHNumber, cmd.GHBody)
		return
	case "ghChecks":
		s.ghChecks(c, cmd.Path)
		return
	case "conversations":
		s.listConversations(c, cmd.Path)
		return
	case "conversationOpen":
		s.conversationOpen(c, cmd.ID, cmd.After)
		return
	case "conversationOlder":
		s.conversationOlder(c, cmd.ID, cmd.Before)
		return
	case "conversationDetail":
		s.conversationDetailReq(c, cmd.ID, cmd.Entry)
		return
	case "conversationClose":
		s.conversationClose(c, cmd.ID)
		return

	case "conversationSearch":
		s.conversationSearch(c, cmd.ID, cmd.Q)
		return
	case "attachImage":
		s.attachImage(c, cmd.ID, cmd.Req, cmd.Name, cmd.MediaType, cmd.Data)
		return
	case "resumeConversation":
		s.resumeConversation(c, cmd.ID, cmd.Path, titleFor(cmd.Text, cmd.Path), cmd.Agent)
		return
	case "recents":
		s.recents(c)
		return
	case "remoteDevices":
		s.remoteDevices(c)
		return
	case "remotePair":
		s.remotePair(c, cmd.Kind)
		return
	case "remoteRevoke":
		// A sealed device may unpair itself and no other (sealed_stage8.go).
		if c.sealed != nil && cmd.ID != "" && cmd.ID == c.device {
			s.revokeSelf(c, cmd.Req)
			return
		}
		s.remoteRevoke(c, cmd.ID)
		return
	case "remoteRename":
		s.remoteRename(c, cmd.Kind, cmd.ID, cmd.Name)
		return
	case "remoteVerify":
		s.remoteVerify(c, cmd)
		return
	case "remoteUnverify":
		s.remoteUnverify(c, cmd)
		return
	case "remoteEnable":
		s.remoteEnable(c, cmd)
		return
	case "remoteDisable":
		s.remoteDisable(c)
		return
	case "remoteRemove":
		s.remoteRemove(c, cmd.Force)
		return
	case "remoteMove":
		s.remoteMove(c, cmd)
		return
	case "remoteReconnect":
		s.remoteReconnect(c)
		return
	case "helpSeen":
		s.markHelpSeen(c)
		return
	case "dismissTip":
		s.dismissTip(c, cmd.ID)
		return
	case "fontSize":
		s.setFontSize(c, cmd.Size)
		return
	case "uiPrefs":
		s.setUIPrefs(c, cmd.UI)
		return
	case "notifications":
		s.setNotifications(c, cmd.Kind == "off")
		return
	case "scrollback":
		s.setScrollback(c, cmd.Size)
		return
	case "updates":
		// Whether releases are fetched and staged is the desk's to say, as
		// restarting onto one is: a switch flipped on a phone changed what
		// the machine downloads and puts in place. The window has already
		// moved its switch, so it is sent the preferences as they stand,
		// which moves it back.
		if c.limited() {
			c.notify("Whether Flockdeck checks for updates is set on the machine it runs on, not from a window reached through the relay", true)
			s.do(func() { c.sendJSON(prefsMsg{Type: "prefs", Prefs: prefsFor(c, s.prefs)}) })
			return
		}
		s.setUpdates(c, cmd.Kind == "off")
		return
	case "checkForUpdate":
		// Reaching GitHub, and downloading a release that turns out to be
		// newer, both take a while -- long past what a handler is meant to
		// hold the connection's read loop up for -- so this runs on its own,
		// as restarting onto an update already does below.
		if c.limited() {
			c.notify("Checking for updates is done on the machine Flockdeck runs on, not from a window reached through the relay", true)
			return
		}
		go func() {
			// Recovered here: a panic in a goroutine of its own, with nothing
			// above it to catch it, ends the whole process and every agent.
			defer s.surviveFor(c, "checking for updates")
			if !c.mayStillAct() {
				c.notify(e2eNotAllowed, true)
				return
			}
			s.checkForUpdates(c)
		}()
		return
	case "helpers":
		s.helpersList(c, cmd.Force)
		return
	case "helperPlan":
		s.helperPlan(c, cmd.ID, cmd.Text)
		return
	case "helperInstall":
		s.helperInstall(c, cmd)
		return
	case "helperStart":
		s.helperStart(c, cmd.ID)
		return
	case "helperStop":
		s.helperStop(c, cmd.ID)
		return
	case "helperOpen":
		s.helperOpen(c, cmd.ID)
		return
	case "helperUninstall":
		s.helperUninstall(c, cmd.ID, cmd.Purge)
		return
	case "listVersions":
		s.listVersions(c)
		return
	case "installVersion":
		s.installVersion(c, cmd.Text)
		return
	case "presence":
		s.setDeskUsed(c, cmd.Kind == "used")
		return
	case "pushNotify":
		s.setPushOffThen(c, cmd.Kind == "off", s.pushPrefsReply(c, cmd.Req))
		return
	case "pushAnonymous":
		s.setPushAnonymousThen(c, cmd.Kind == "on", s.pushPrefsReply(c, cmd.Req))
		return
	case "pushDelay":
		s.setPushDelayThen(c, cmd.Size, s.pushPrefsReply(c, cmd.Req))
		return
	case "pushPrefsGet":
		s.sendPushPrefs(c, cmd.Req)
		return
	case "resetTips":
		s.resetTips(c)
		return
	case "cursorBlink":
		s.setCursorSteady(c, cmd.Kind == "off")
		return
	case "cursorStyle":
		s.setCursorStyle(c, cmd.Text)
		return
	case "screenReader":
		s.setScreenReader(c, cmd.Kind == "on")
		return
	case "statusLine":
		s.setStatusLine(c, cmd.Text)
		return
	case "panes":
		s.setPanes(c, cmd.Text)
		return
	case "fontFamily":
		s.setFontFamily(c, cmd.Text)
		return
	case "railExpanded":
		s.setRailExpanded(c, cmd.Kind == "on")
		return
	case "railWidth":
		s.setRailWidth(c, cmd.Size)
		return
	case "theme":
		s.setTheme(c, cmd.Text)
		return
	case "accentColor":
		s.setAccentColor(c, cmd.Text)
		return
	case "autoReviewDefault":
		s.setAutoReviewDefault(c, cmd.Kind == "on")
		return
	case "jevStatus":
		// Sending terminal output to a third party is the desk's to allow, and
		// never something a window reached through the relay can switch on:
		// the relay is meant to be blind to terminal content, and this would
		// have the machine start sending it elsewhere. Switching it off is
		// always allowed. The window has already moved its switch, so a
		// refusal sends it the preferences as they stand, which moves it back.
		if c.limited() && cmd.Kind == "on" {
			c.notify("Sending terminal output to TypeSafe can only be turned on on the machine Flockdeck runs on, not from a window reached through the relay", true)
			s.do(func() { c.sendJSON(prefsMsg{Type: "prefs", Prefs: prefsFor(c, s.prefs)}) })
			return
		}
		s.setJevStatus(c, cmd.Kind == "on")
		return
	case "conflictRadar":
		s.setConflictRadar(c, cmd.Kind == "on")
		return
	case "wakeSwitch":
		s.setWakeSwitch(c, cmd)
		return
	case "recordPane":
		s.recordPane(c, cmd)
		return
	case "setRemoteArtifacts":
		s.setRemoteArtifacts(c, cmd)
		return
	case "revokeArtifactDevice":
		s.revokeArtifactDevice(c, cmd)
		return
	case "stopRemoteArtifacts":
		s.stopRemoteArtifacts(c, cmd)
		return
	case "exportTranscript":
		s.exportTranscript(c, cmd)
		return
	case "revealTranscript":
		s.revealTranscript(c, cmd)
		return
	case "openRecordings":
		s.openRecordings(c)
		return
	case "paneInfo":
		s.paneInfo(c, cmd)
		return
	case "paneSend":
		s.paneSend(c, cmd)
		return
	case "permissionAnswer":
		s.permissionAnswer(c, cmd)
		return
	case "findPane":
		s.findPane(c, cmd)
		return
	case "jevKey":
		s.jevKey(c, cmd.Kind, cmd.Text)
		return
	case "setKeybinding":
		s.setKeybinding(c, cmd.ID, cmd.Text)
		return
	case "resetKeybinding":
		s.resetKeybinding(c, cmd.ID)
		return
	case "resetKeybindings":
		s.resetKeybindings(c)
		return
	case "forgetRecent":
		// On the workspace goroutine, where opening or switching to a project
		// rewrites the same list (TouchRecent). Each is a read and a rewrite
		// of the whole file, and side by side one could put back what the
		// other had just taken out -- as could two windows forgetting at once.
		if err, ok := ask(s, func() error { return store.ForgetRecent(cmd.Root) }); ok && err != nil {
			// The list is about to be sent again with the project still on
			// it; without this the entry just refuses to go away.
			c.notify("Could not forget "+filepath.Base(cmd.Root)+": "+err.Error(), true)
		} else if ok {
			// A forgotten project takes its name, its archive mark and its
			// place with it; the workspace's cached copy of them is what an
			// open project is drawn from, and would hand them back to the
			// project when it is next opened, until a restart.
			s.ws.ReloadProjectMeta()
			s.wakeAsked()
		}
		s.recents(c)
		return
	case "renameProject":
		// On the workspace goroutine, guarded against opening or touching a
		// project the same way forgetRecent's own write is: both rewrite the
		// same file, and side by side one could put back what the other had
		// just changed.
		//
		// The workspace's copy of the metadata is reloaded in the same step.
		// Reloaded afterwards on this window's own goroutine, two windows could
		// write v1 and v2 and then store them in the other order, leaving the
		// cache with the older one.
		if err, ok := ask(s, func() error {
			if err := s.knownProject(cmd.Root); err != nil {
				return err
			}
			return s.saveProjectMeta(func() error { return store.SetProjectName(cmd.Root, cmd.Text) })
		}); ok {
			if err != nil {
				c.notify("Could not rename "+filepath.Base(cmd.Root)+": "+err.Error(), true)
			} else {
				// The open project's own name, part of the main snapshot
				// rather than the recent list, has to be told to look again
				// too -- ReloadAgents is why the picker's other settings do
				// the same after a save (saveProjectMeta reloads it).
				s.wakeAsked()
			}
		}
		s.recents(c)
		return
	case "archiveProject":
		if err, ok := ask(s, func() error {
			if err := s.knownProject(cmd.Root); err != nil {
				return err
			}
			return s.saveProjectMeta(func() error { return store.SetProjectArchived(cmd.Root, cmd.Archived) })
		}); ok {
			if err != nil {
				verb := "archive"
				if !cmd.Archived {
					verb = "unarchive"
				}
				c.notify("Could not "+verb+" "+filepath.Base(cmd.Root)+": "+err.Error(), true)
			} else {
				s.wakeAsked()
			}
		}
		s.recents(c)
		return
	case "reorderProjects":
		if err, ok := ask(s, func() error {
			return s.saveProjectMeta(func() error { return store.ReorderProjects(cmd.Roots) })
		}); ok {
			if err != nil {
				c.notify("Could not reorder projects: "+err.Error(), true)
			} else {
				s.wakeAsked()
			}
		}
		s.recents(c)
		return
	case "removeProject":
		// Closing it, if it is open, and forgetting it happen as one step on
		// the workspace goroutine, the same way renameProject's write does --
		// a window drawing the picker mid-remove must not see it closed with
		// the recent list still holding it, or forgotten while it is still
		// open and showing in the switcher.
		//
		// The last open project can't be closed (CloseProject itself simply
		// declines), and must not be silently forgotten out from under
		// itself either: the picker would show nothing open at all.
		err, ok := ask(s, func() error {
			if !c.stillMay() {
				return errors.New(e2eNotAllowed)
			}
			if _, open := s.ws.OpenRootFor(cmd.Root); open && len(s.ws.Projects()) <= 1 {
				return fmt.Errorf("%s can't be removed: close another project first, or it would leave nothing open", filepath.Base(cmd.Root))
			}
			if err := s.ws.CloseProject(cmd.Root); err != nil {
				// CloseProject also fails after the project has closed, when
				// its layout could not be saved. The project is being removed,
				// so that layout is not wanted; reporting the failure and
				// leaving it in the recent list kept a closed project listed.
				if _, stillOpen := s.ws.OpenRootFor(cmd.Root); stillOpen {
					return err
				}
			}
			return store.ForgetRecent(cmd.Root)
		})
		if ok {
			if err != nil {
				c.notify("Could not remove "+filepath.Base(cmd.Root)+": "+err.Error(), true)
			} else {
				// See forgetRecent: the forgotten entry's settings go from
				// the workspace's cache too.
				s.ws.ReloadProjectMeta()
				s.wakeAsked()
			}
		}
		s.recents(c)
		return
	}

	s.do(func() {
		// Recovered here rather than by the workspace goroutine's own guard,
		// so that it is this window that is told.
		defer s.surviveFor(c, "handling "+cmdName(cmd.Cmd))
		// Looked at again on the goroutine that does it.
		if cmd.outsideProjects && !c.lifted() {
			c.notify(remotePathsDeskOnly, true)
			return
		}
		if e2eLifted[cmd.Cmd] && !c.stillAllowed(cmd) {
			return
		}
		ws := s.ws
		switch cmd.Cmd {
		case "newTab":
			s.newTabFor(cmd)
		case "closeTab":
			if locked := ws.TabLockedPanes(cmd.ID); len(locked) > 0 {
				c.notify(lockedTabNotice(len(locked)), true)
				return
			}
			ws.CloseTab(cmd.ID)
		case "selectTab":
			// A tab bar drawn before another window closed the tab: the click
			// did nothing, and said nothing, as it now says it does.
			if ws.Tab(cmd.ID) == nil {
				c.notify(tabGone, true)
				return
			}
			ws.SelectTab(cmd.ID)
		case "nextTab":
			ws.NextTab()
		case "prevTab":
			ws.PrevTab()
		case "renameTab":
			// The same for a rename dialog, where the name just typed simply
			// vanished.
			if ws.Tab(cmd.ID) == nil {
				c.notify(tabGone, true)
				return
			}
			// An emptied name is how a tab goes back to naming itself: it
			// is what someone tries first, and the rename dialog's "Use the
			// automatic title" sends the same. Refusing it, as this did,
			// left a tab named once with no way back at all.
			if title := tabTitle(cmd.Text); title != "" {
				ws.NameTab(cmd.ID, title)
			} else if !ws.UseAutoTitle(cmd.ID) {
				c.notify("This tab already has its automatic title", false)
			}
		case "openProject":
			// A path that is not absolute is resolved against the directory
			// flockdeck was launched from, which the window knows nothing about
			// and did not mean. An empty one resolves to that directory
			// exactly: it opens as a project, becomes the active one, and gets
			// an agent started in it, while the projects the person was
			// working in drop off the tab bar until they think to close it
			// again. Everything the page sends here comes from a directory
			// listing or the recent list and is absolute already.
			// Quotes around it -- Explorer's "Copy as path" puts them there --
			// are not part of it.
			path := unquotePath(cmd.Path)
			if !filepath.IsAbs(path) {
				c.notify("A project has to be named by its full path", true)
				return
			}
			// The recent-projects list and the folder browser open a project
			// by its path whether it is open already or not, and one that is
			// is only switched to. "opened app" said for that reads as a
			// second copy of it having been started.
			before := len(ws.Projects())
			if err := ws.OpenProject(path); err != nil {
				c.notify(err.Error(), true)
				return
			}
			if len(ws.Projects()) == before {
				c.notify("Switched to "+filepath.Base(path)+", which was already open", false)
			} else {
				c.notify("Opened "+filepath.Base(path), false)
			}
		case "selectProject":
			ws.SelectProject(cmd.Root)
		case "selectRepo":
			// Picking one entry out of a project's own expanded member list,
			// or a worktree-panel row that names a repo directly: unlike
			// selectProject, this lands on the repo named rather than the
			// one the project was last left on.
			ws.SelectRepo(cmd.Root)
		case "closeProject":
			if err := ws.CloseProject(cmd.Root); err != nil {
				c.notify(err.Error(), true)
			}
		case "addRepoToGroup":
			// Root names the project -- any of its members does -- and Path
			// the folder to add, the same shape as openProject.
			path := unquotePath(cmd.Path)
			if !filepath.IsAbs(path) {
				c.notify("A repo has to be named by its full path", true)
				return
			}
			if err := ws.AddRepoToGroup(cmd.Root, path); err != nil {
				c.notify(err.Error(), true)
				return
			}
			c.notify("Added "+filepath.Base(path)+" to the project", false)
		case "removeRepoFromGroup":
			if err := ws.RemoveRepoFromGroup(cmd.Root); err != nil {
				c.notify(err.Error(), true)
			}
		case "renameGroup":
			if err := ws.RenameGroup(cmd.Root, cmd.Text); err != nil {
				c.notify(err.Error(), true)
			}
		case "groupProjects":
			if _, err := ws.NewGroupFrom(cmd.Roots, cmd.Text); err != nil {
				c.notify(err.Error(), true)
			}
		case "splitPane":
			if !focusFor(ws, cmd.ID) {
				c.notify(paneGone, true)
				return
			}
			s.splitPaneFor(cmd)
		case "closePane":
			id := paneIDFor(ws, cmd.ID)
			if ws.PaneLocked(id) {
				c.notify(lockedPaneNotice, true)
				return
			}
			if !ws.ClosePaneByID(id) {
				c.notify(paneGone, true)
				return
			}
		case "closeFinishedPanes":
			panes, tabs, locked := ws.CloseFinishedPanes()
			c.notify(closedFinishedNotice(panes, tabs, locked), locked > 0 && panes == 0)
		case "lockPane":
			if !ws.SetPaneLocked(paneIDFor(ws, cmd.ID), cmd.Locked) {
				c.notify(paneGone, true)
				return
			}
		case "paneName":
			// The person at the window may name any pane. Empty text clears the
			// label, and the pane is called by its peer or directory name again.
			if _, err := ws.SetPaneLabel("", paneIDFor(ws, cmd.ID), cmd.Text); err != nil {
				c.notify(paneGone, true)
				return
			}
		case "focusPane":
			ws.FocusPane(cmd.ID)
		case "restartPane":
			// Kind "terminal" restarts a structured pane that has stopped as
			// the terminal version of its agent (see Workspace.TerminalWayBack).
			if cmd.Kind == "terminal" {
				if err := ws.RestartPaneAsTerminal(paneIDFor(ws, cmd.ID)); err != nil {
					c.notify(err.Error(), true)
					return
				}
				break
			}
			if !ws.RestartPaneByID(paneIDFor(ws, cmd.ID)) {
				c.notify(paneGone, true)
				return
			}
		case "toggleZoom":
			if !ws.ToggleZoomByID(paneIDFor(ws, cmd.ID)) {
				c.notify(paneGone, true)
				return
			}
		case "mutePane":
			if !ws.SetPaneMuted(cmd.ID, cmd.Muted) {
				c.notify(paneGone, true)
				return
			}
			s.wakeAsked()
		case "promote":
			// The person's own act on their machine: what an agent is told it is
			// decides what it may do, so a window reached through the relay does
			// not make one.
			if c.limited() {
				c.notify("Making an agent the manager is done on the machine Flockdeck runs on, not from a window reached through the relay", true)
				return
			}
			if err := ws.PromotePane(paneIDFor(ws, cmd.ID), cmd.Role); err != nil {
				c.notify(err.Error(), true)
				return
			}
			s.saveLayouts()
			s.wakeAsked()
		case "autoReview":
			if p := ws.Pane(cmd.ID); p != nil && !p.IsAgent() {
				c.notify(autoReviewShellNotice, true)
				return
			}
			if !ws.SetPaneAutoReview(cmd.ID, cmd.AutoReview) {
				c.notify(paneGone, true)
				return
			}
			// Saved now rather than at the next tick, so a crash right after
			// the toggle does not lose it.
			s.saveLayouts()
			s.wakeAsked()
		case "movePane":
			if err := ws.MovePane(cmd.ID, cmd.Target, parseEdge(cmd.Edge)); err != nil {
				c.notify(err.Error(), true)
				return
			}
		case "swapPanes":
			if err := ws.SwapPanes(cmd.ID, cmd.Target); err != nil {
				c.notify(err.Error(), true)
				return
			}
		case "movePaneDir":
			if err := ws.MovePaneDir(parseDirection(cmd.Dir)); err != nil {
				c.notify(err.Error(), true)
				return
			}
		case "movePaneToTab":
			if err := ws.MovePaneToTab(cmd.ID, cmd.Target); err != nil {
				c.notify(err.Error(), true)
				return
			}
		case "movePaneToNewTab":
			if err := ws.MovePaneToNewTab(cmd.ID); err != nil {
				c.notify(err.Error(), true)
				return
			}
		case "tilePanes":
			if err := ws.TilePanes(); err != nil {
				c.notify(err.Error(), true)
				return
			}
		case "moveTab":
			if err := ws.MoveTab(cmd.ID, cmd.Target); err != nil {
				c.notify(err.Error(), true)
				return
			}
		case "mergeTab":
			if err := ws.MergeTab(cmd.ID, cmd.Target, parseDir(cmd.Dir)); err != nil {
				c.notify(err.Error(), true)
				return
			}
		case "mergeAllTabs":
			if err := ws.MergeTabsInProject(cmd.ID, parseDir(cmd.Dir)); err != nil {
				c.notify(err.Error(), true)
				return
			}
		case "setWeights":
			if t := ws.CurrentTab(); t != nil {
				if n := t.Tree.FindNode(cmd.Node); n != nil {
					n.SetChildWeights(cmd.Weights)
				}
			}
		case "resize":
			ws.ResizePaneTerminal(cmd.ID, cmd.Cols, cmd.Rows)
		case "toggleBroadcast":
			ws.ToggleBroadcast()
		case "toggleBroadcastMember":
			if !focusFor(ws, cmd.ID) {
				c.notify(paneGone, true)
				return
			}
			ws.ToggleBroadcastMember()
		case "sendPrompt":
			// Text typed into a pane is not for /ws/control, which the relay can
			// read and forge. The encrypted control socket may send it, with
			// its rights (control_e2e_act.go).
			if c.limited() {
				c.notify(paneSendDeskOnly, true)
				return
			}
			// The bar names the pane it was opened on, and the prompt goes
			// there. Focus can move while it is open -- the desk clicking
			// another pane, a spawned helper opening in a tab, a pane picked
			// from the agents list -- and the prompt went to whichever pane had
			// it by the time it was sent. A pane no longer in the tab on screen
			// is not guessed at. A window that names none still sends to the
			// focused pane.
			focus := ""
			if t := ws.CurrentTab(); t != nil {
				focus = t.Focus
				if cmd.ID != "" {
					if t.Tree.Find(cmd.ID) == nil {
						c.notify("The pane that prompt was written for is no longer in the tab on screen, so it was not sent. ↑ in the prompt bar brings it back", true)
						return
					}
					focus = cmd.ID
				}
			}
			// Only a pane with a process running takes the text. With the
			// focused one stopped and nothing else in the broadcast it went
			// nowhere, while the prompt bar closed as though it had been sent.
			if len(ws.BroadcastTargetsFor(focus)) == 0 {
				c.notify("Nothing in this tab is running to send that to. Restart the pane and send it again", true)
				return
			}
			ws.SendPromptTo(focus, cmd.Text, true)
		case "save":
			_ = ws.SaveAll()
		case "detach":
			// Keep the agents running after the window goes; the window closes
			// itself once it has been told the detach took effect.
			//
			// A window through the relay closing never stopped anything, so
			// for one there is nothing to detach -- marking the instance would
			// only stop the window on the desk quitting when its owner closes
			// it. Nor is it told it has been detached: a page the browser did
			// not open by script cannot close itself, and one left believing
			// it is on its way out stops reconnecting when the relay blinks,
			// looking live and answering nothing. It is told what is true
			// instead.
			if c.remote {
				c.notify("Closing a window reached through the relay never stops the agents, so there is nothing to detach", false)
				return
			}
			s.Detach()
			// A layout that cannot be saved is no reason not to detach: the
			// agents run on, and the save is tried again every half minute.
			// But the window closes itself once told it has detached, and
			// the failure went with it unread, so it is kept open and told.
			if err := ws.SaveAll(); err != nil {
				c.notify("Detached, but the layout could not be saved, so a crash now would lose what changed since it last was ("+err.Error()+"); the agents keep running, the save is tried again every half minute, and this window can be closed", true)
				return
			}
			c.sendJSON(map[string]any{"type": "detached"})
		case "quit":
			// Quitting stops every agent on this machine, and the instance
			// cannot be started again from a remote window -- which is why the
			// help promises that a remote window cannot quit it. /quit keeps
			// that promise by wanting the token; this is the other way in.
			if c.limited() {
				c.notify("A window reached through the relay cannot quit Flockdeck. Quit it on the machine it runs on", true)
				return
			}
			if err := ws.SaveAll(); err != nil && !s.askedAgainPastFailedSave() {
				c.notify("The layout could not be saved, so Flockdeck did not quit: quitting now would lose what changed since it last was ("+err.Error()+"). Quit again to quit anyway.", true)
				return
			}
			go s.requestQuit()
		case "restart":
			// A restart is a quit that comes back, and stops every agent on
			// the way just as quitting does -- and a relaunch that fails leaves
			// nothing a phone can start again. So it is the desk's, as Quit is.
			// The window hides the offer; this is for one that sends it anyway.
			if c.limited() {
				c.notify("A window reached through the relay cannot restart Flockdeck. Restart it on the machine it runs on", true)
				return
			}
			// The layout is saved here as well as by the shutdown, because a
			// restart is the one quit the user expects to come back to exactly
			// what they were looking at -- and one that could not be saved
			// would come back to something else.
			if err := ws.SaveAll(); err != nil && !s.askedAgainPastFailedSave() {
				c.notify("The layout could not be saved, so Flockdeck did not restart: it would come back without what changed since it last was ("+err.Error()+"). Restart again to restart anyway.", true)
				return
			}
			go s.requestRestart()
		default:
			return
		}
		s.wakeAsked()
	})
}

// askedAgainPastFailedSave reports whether a quit or restart may go ahead
// although the layout could not be saved.
//
// Both used to go ahead regardless, and whatever had changed since the last
// save was lost without a word. The first is now turned down, with the reason.
// Asking again soon after is the person having been told and choosing to lose
// it -- a disk that has filled up may stay full, and flockdeck has still to be
// quittable -- so that goes ahead. It runs on the workspace goroutine, which
// is what keeps unsavedAskedAt free of a lock of its own.
func (s *Server) askedAgainPastFailedSave() bool {
	if !s.unsavedAskedAt.IsZero() && time.Since(s.unsavedAskedAt) < askAgainWithin {
		return true
	}
	s.unsavedAskedAt = time.Now()
	return false
}

// askAgainWithin is how soon a quit or restart turned down for a failed save
// has to be asked again to go ahead anyway.
const askAgainWithin = 2 * time.Minute

// cmdName names a command for a message. The name arrives from the page, so it
// is clamped rather than repeated back whole.
func cmdName(cmd string) string {
	if cmd == "" {
		return "a command"
	}
	const limit = 24
	if r := []rune(cmd); len(r) > limit {
		cmd = string(r[:limit]) + "…"
	}
	return "the " + cmd + " command"
}

// paneGone is what a window is told when it acts on a pane that has since
// been closed, most often because another window closed it first.
const paneGone = "That pane is no longer open"

// autoReviewShellNotice answers an autoReview command for a shell pane.
// Auto-review works on the agent's PreToolUse calls, and a shell makes none.
const autoReviewShellNotice = "Auto-approve read-only is for agent panes. A shell makes no tool calls to approve"

// tabGone is paneGone for a tab, renamed or switched to from a tab bar or a
// dialog drawn before another window closed it.
const tabGone = "That tab is no longer open"

// closedFinishedNotice says what closeFinishedPanes did. It runs with no
// confirmation at all, so closing nothing has to say so as plainly as closing
// several does -- otherwise either looks like the click did nothing.
//
// plural (history.go) is safe to reach for here even though it reads "1
// unit" for a zero count: panes is never zero below the guard above it, and
// tabs is only ever passed while positive.
func closedFinishedNotice(panes, tabs, locked int) string {
	if panes == 0 {
		if locked > 0 {
			return fmt.Sprintf("No finished panes closed: %s locked", lockedCount(locked))
		}
		return "No finished panes to close"
	}
	msg := fmt.Sprintf("Closed %s", plural(panes, "finished pane"))
	if tabs > 0 {
		msg += fmt.Sprintf(" and %s", plural(tabs, "empty tab"))
	}
	if locked > 0 {
		msg += fmt.Sprintf("; %s locked", lockedCount(locked))
	}
	return msg
}

// lockedCount is "1 is" / "3 are" for the finished panes left open by a lock.
func lockedCount(n int) string {
	if n == 1 {
		return "1 is"
	}
	return fmt.Sprintf("%d are", n)
}

// lockedPaneNotice is what closing a locked pane from a window is answered
// with: it is refused, and the way out is named.
const lockedPaneNotice = "That pane is locked; unlock it to close it"

// lockedTabNotice is lockedPaneNotice for closing a tab that holds locked
// panes.
func lockedTabNotice(n int) string {
	if n == 1 {
		return "That tab has a locked pane; unlock it to close the tab"
	}
	return fmt.Sprintf("That tab has %d locked panes; unlock them to close the tab", n)
}

// focusFor moves focus onto the pane a command names and reports whether the
// command should go ahead.
//
// The commands that use it all act on whichever pane has focus. FocusPane
// ignores a pane that is not in the current tab, so a stale click — on a pane
// closed a moment ago, or from a window still showing an older layout — would
// leave focus where it was and quietly close or restart the wrong agent
// instead. An empty id is the keyboard's way of saying "the focused pane" and
// is always allowed.
func focusFor(ws *workspace.Workspace, id string) bool {
	if id == "" {
		return true
	}
	ws.FocusPane(id)
	t := ws.CurrentTab()
	return t != nil && t.Focus == id
}

// paneIDFor resolves what a command names: the pane it gives an id for, or,
// when it gives none, the one focused in the tab on screen -- the keyboard's
// way of asking for "whichever pane has focus" without knowing its id.
//
// closePane, restartPane and toggleZoom act on the pane by id, in whichever
// tab it is actually in, rather than through focusFor: that only ever finds a
// pane in the tab already on screen, which refused a helper sitting in any
// other tab as though it had already gone.
func paneIDFor(ws *workspace.Workspace, id string) string {
	if id != "" {
		return id
	}
	if t := ws.CurrentTab(); t != nil {
		return t.Focus
	}
	return ""
}

// tabTitle cleans up a hand-typed tab name. The front end only checks that
// something was typed, so a name of nothing but spaces would otherwise leave a
// tab with no label at all and no way to tell it from its neighbours, and a
// pasted paragraph would push every other tab off the bar.
func tabTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	// Longer than the titles the workspace picks for itself, since this one
	// was chosen deliberately, but still bounded.
	const limit = 40
	if r := []rune(s); len(r) > limit {
		return strings.TrimSpace(string(r[:limit])) + "…"
	}
	return s
}

// activeRoot reads the active project's root on the workspace goroutine.
// ActiveRoot is a plain field read with no lock behind it, so the worktree and
// review commands — which all run on a connection goroutine — cannot call it
// directly without racing whichever command last switched project.
func (s *Server) activeRoot() string {
	root, _ := ask(s, s.ws.ActiveRoot)
	return root
}
