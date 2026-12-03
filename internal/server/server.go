// Package server exposes the workspace to the browser front end.
//
// It listens on the loopback interface only and requires a token that is
// generated per run, so nothing else on the machine can drive the agents
// through it. The window is handed it through a one-time link (see
// WindowURL), never in the URL on its browser's command line.
package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/jmwri/flockdeck/internal/structured"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jmwri/flockdeck/internal/changes"
	"github.com/jmwri/flockdeck/internal/helpers"
	"github.com/jmwri/flockdeck/internal/keytable"
	"github.com/jmwri/flockdeck/internal/spend"
	"github.com/jmwri/flockdeck/internal/store"
	"github.com/jmwri/flockdeck/internal/workspace"
)

// tokenCookie carries the session token once the window has loaded, so asset
// and WebSocket requests do not have to repeat it in every URL. It is the stem
// of the cookie's name rather than the whole of it: see cookieName.
const tokenCookie = "flockdeck_token"

// cookieName is the cookie this instance keeps its token in, named for the
// port it listens on.
//
// A cookie belongs to a host and takes no notice of the port. Two instances on
// 127.0.0.1 -- a -solo run beside the usual one, whose windows share the one
// browser profile in the state directory -- therefore wrote the same cookie,
// and the second window to load replaced the first one's token with its own.
// The first window carried on only until it next opened a socket, for a new
// pane or a reconnect, and was then turned away by its own instance.
func (s *Server) cookieName() string {
	return tokenCookie + "_" + strconv.Itoa(s.ln.Addr().(*net.TCPAddr).Port)
}

// stateInterval is the shortest gap between two state pushes made for the
// agents' own account. They produce output continuously; the tab bar does not
// need to be rebuilt for every chunk.
//
// Ten a second is as fast as this is worth doing. What it carries is a status
// word, a detail line and a few counts, and nobody can read those changing
// faster than that — while each one costs the window a parse and a full redraw
// of the tab bar, every pane header and the summary, taken from the same thread
// that is drawing the terminals. It used to be twenty-five a second because the
// same number decided how long a person waited to see their own click; now that
// those are separate, this one can be set on its own merits.
const stateInterval = 100 * time.Millisecond

// askedInterval is the same for a change somebody just asked for. It is a
// floor rather than a pace: it exists only so that a client sending commands
// as fast as it can cannot spin the push loop, and is short enough that
// nobody sees it.
const askedInterval = 5 * time.Millisecond

// Server serves the front end and the live connections behind it.
type Server struct {
	// signIns are the panes that started a sign-in (structuredsignin.go), the
	// newest last. Used on the workspace goroutine only.
	signIns []*structured.Runtime

	// static is the front end the program gave in Config, and staticRemote the
	// one for windows reached through the relay, when it gave another.
	static       fs.FS
	staticRemote fs.FS
	// keys is the key table the server was given (Config.Keys).
	keys keytable.Table
	// helpOnce is Config.HelpJSON, encoded once for each form.
	helpOnce func(tree bool) ([]byte, error)
	ws       *workspace.Workspace
	token    string

	// checks is what the changes view remembers of the checks it ran.
	checks checkRuns
	// pins is the check commands the person confirmed (changes_pin.go).
	pins checkPins
	// facts remembers what git said of a branch for the merge gate (changes_gate.go).
	facts changes.FactCache

	// structuredPane turns a pane id into a pane an agent drives over ACP, for
	// permissionAnswer; nil until the workspace sets it, and then no pane is one.
	structuredPane func(paneID string) (StructuredPane, bool)

	// hosts is the set of Host header values the loopback listener answers to,
	// and hostLog limits how often a refusal is written to stderr; see
	// guardHosts. The relay window does not use them.
	hosts   *hostAllow
	hostLog hostRefusals

	// rp is what a repaint does at each step; see repaintHooks.
	rp repaintHooks

	// paneFound, when set, is called by a terminal socket once it has found
	// its pane and before it does anything else, so that a test can stall the
	// workspace goroutine at exactly that point.
	paneFound func()

	// links are the one-time links a window may be opened with, each with
	// when it stops working. linkLife is windowLinkLife, read once as the
	// server is made. See WindowURL.
	linkMu   sync.Mutex
	links    map[string]linkEntry
	linkLife time.Duration

	// spent is what became of a link once it left links -- used, or run out
	// before anything did -- kept for linkFateRetention so a load that
	// arrives at it anyway can be told which, in the house style, rather than
	// a bare refusal that reads as this program being broken. See
	// serveLinkGone.
	spentMu sync.Mutex
	spent   map[string]linkFateEntry
	// linkLog limits how often serveLinkGone writes to error.log.
	linkLog logGate

	ln   net.Listener
	http *http.Server

	mu sync.Mutex
	// clients is every window connected, from the moment its socket opens,
	// and whether it has been handed its hello: only a window that has is
	// sent the state (see greetedClients), while every one of them counts
	// and is sent notices.
	clients map[*controlClient]bool

	// lastState is the encoded snapshot that was last broadcast, kept so an
	// unchanged one is not sent again. broadcastState sets it and a window
	// connecting empties it, both on the workspace goroutine, which is what
	// keeps it free of a lock of its own.
	lastState []byte

	// cmds serialises every access to the workspace, which is not safe for
	// concurrent use and is now reached from many connection goroutines.
	cmds  chan func()
	dirty chan struct{}
	// asked is dirty for a change a person just made, which is held back for
	// far less: they are watching for it, and there are only ever a few.
	asked  chan struct{}
	closed chan struct{}
	// gitNow asks the git loop for an out-of-turn refresh, so a window that
	// has just opened does not have to wait out the interval for its branch
	// labels.
	gitNow chan struct{}
	once   sync.Once

	// gitShown is the project whose checkouts the git loop was last asked to
	// read as the one on screen, and gitAllAt when every open project's were
	// last read for the overview of every pane. Both belong to the workspace
	// goroutine.
	gitShown string
	gitAllAt time.Time
	// teamAt is when the Team panels were last sent a picture, and teamArmed says
	// a push held back for teamInterval is waiting for it to pass. Both belong
	// to the workspace goroutine.
	teamAt    time.Time
	teamArmed bool
	// graphAt and graphArmed do the same for the graph view's pushes.
	graphAt        time.Time
	graphArmed     bool
	graphTickArmed bool
	// relayTeamsAt, relayTeamsArmed and relayTickArmed do the same for the
	// relay form of the teams (relayteams.go), and relayWatching says a window
	// through the relay was open at the last push.
	relayTeamsAt    time.Time
	relayTeamsArmed bool
	relayTickArmed  bool
	relayWatching   bool
	// structAt and structArmed are the same for the structured pane pushes.
	structAt    time.Time
	structArmed bool
	// graphStatics is each watched project's message part of the
	// graph, and graphBuilds how many times one was built.
	graphStatics map[string]*graphStatic
	graphBuilds  int
	// graphTickEvery is how often a watched graph is looked at with nothing
	// else waking the server, and graphNow the clock it is read by (nil is the
	// real one). Both are fields so that a test sets them for its own server.
	graphTickEvery time.Duration
	graphNow       func() time.Time
	// teamCache is each watched project's encoded picture and what it was built
	// from; see teamData.
	teamCache map[string]teamCached
	// gitEvery is gitStatusInterval as it was when this server was made, so
	// that a test can set the package's and have no goroutine of an earlier
	// server read it.
	gitEvery time.Duration
	// gitReads counts the refreshes of the panes' checkouts that are running
	// on a goroutine of their own. A refresh reads the preferences file, which
	// moves a damaged one aside, so a test that damages the file has to know
	// none is still to come; see quietGit.
	gitReads atomic.Int32

	// loopDone is closed when the workspace goroutine returns. See Stopped.
	loopDone chan struct{}

	// connWG counts every goroutine a control connection owns: its own read
	// loop plus writeLoop, keepalive and the cancel-on-close watcher it
	// starts (see handleControl). http.Shutdown does not touch a hijacked
	// connection, so without this Close could return, and a test's cleanup
	// could go on to the next test, while one of these was still mid-command
	// -- reading a package variable (usageOf, commitReviewed and the like)
	// the next test is about to reassign.
	connWG sync.WaitGroup

	// prefs is what the interface remembers about this person rather than
	// about a workspace. It is read and written only on the workspace
	// goroutine, which is what keeps it free of a lock of its own.
	prefs store.Prefs
	// accessState is what each paired device may do, published from prefs for
	// the connection goroutines to read; see viewerrole.go.
	accessState

	// The agent catalog as it was last built, which project it was built for,
	// and when. Every snapshot carries it and snapshots are built ten times a
	// second, while working it out means reading a file and searching PATH
	// once per agent; agentProbeInterval is how long an answer stands. Like
	// prefs, these are touched only on the workspace goroutine.
	agents        agentCatalog
	agentsRoot    string
	agentsAt      time.Time
	agentsProbing bool
	// agentsAgain is a refresh asked for while a probe was running, which
	// probeDone runs once that probe has landed.
	agentsAgain bool

	// detached, when set, means the application should keep running after its
	// last window closes so the agents carry on.
	detached atomic.Bool

	// unsavedAskedAt is when a quit or restart was last turned down because
	// the layout could not be saved. See askedAgainPastFailedSave. It is
	// touched only on the workspace goroutine.
	unsavedAskedAt time.Time

	// OnLastClientGone is called when the final window closes, so the
	// application can decide whether to shut down.
	OnLastClientGone func()
	// helperSup and helperInst run and install helper apps; see helpers.go.
	// Guarded by mu.
	helperSup  *helpers.Supervisor
	helperUI   helperState
	helperWG   sync.WaitGroup // background helper work (lookups, installs), so a test can wait for it
	helperInst *helpers.Installer

	// exports are the transcript exports under way; see recording.go.
	exports exports
	// artifacts is the state of the artifacts socket; see artifacts_socket.go.
	artifacts artifactState

	// OnQuit is called when a shutdown is requested from the interface or by
	// another launch of the binary.
	OnQuit func()
	// OnRestart is called when the interface asks to come back up on a newly
	// downloaded version. It is separate from OnQuit because the shutdown has
	// to know whether to start the program again once it has replaced it.
	OnRestart func()
	// OnDetach is called when the instance becomes detached -- from a window,
	// or by -detach at start -- once each time it goes from attached to
	// detached, and never on the workspace goroutine. It is how the application
	// lets go of what tied it to the way it was started: on Windows, the console
	// a -no-window run was launched from, whose closing would otherwise end it.
	OnDetach func()
	// OnCheckForUpdates is called when the interface asks to check for a
	// newer release right now, rather than waiting for however much is left
	// of the background watcher's next round. Unlike that watcher, which is
	// silent unless something changes, this is a person waiting on an answer:
	// what it returns is told to the window that asked, whatever it found.
	OnCheckForUpdates func() (message string, isErr bool)
	// OnListVersions is called when the version picker opens, for recent
	// published releases to choose from rather than only ever the latest.
	OnListVersions func(ctx context.Context) ([]VersionView, error)
	// OnInstallVersion is called when the picker's choice is made: download,
	// check and stage the named release, forward or back, the way
	// OnCheckForUpdates stages the latest. What it returns is told to the
	// window that asked, the same way OnCheckForUpdates's answer is.
	OnInstallVersion func(ctx context.Context, version string) (message string, isErr bool)

	// update is the release waiting to be applied, if one has been downloaded.
	// It is read on every snapshot and written by whatever is watching for
	// releases, so it is held as a pointer that is swapped rather than a
	// struct that is edited.
	update atomic.Pointer[UpdateView]

	// recall says the version this instance is running has been pulled, if
	// the background watcher has found it on the site's recall list. See
	// RecallView: it is a distinct signal from update, which only ever says
	// something newer exists, never that what is already running is known-bad.
	recall atomic.Pointer[RecallView]

	// paneLookup, usageRefresh, pingInterval and pingTimeout are the package
	// variables of the same names, and saveInterval is layoutSaveInterval, read
	// once as the server is made. A test shortens them for the server it makes,
	// and a goroutine an earlier test's server left running would otherwise be
	// reading them while the next test writes them.
	paneLookup, usageRefresh, saveInterval time.Duration
	pingInterval, pingTimeout              time.Duration
	// ptyRecheck is how often an open relay terminal socket is looked at again
	// (see watchPtyInput); zero is ptyRecheckDefault.
	ptyRecheck time.Duration
	// conversations is allConversations, read once as the server is made, for
	// the same reason: a test replaces it on its own server, not for them all.
	conversations conversationSource

	// mux is every route the window uses. It is kept so that the same routes
	// can be served a second time, to windows reached through the relay.
	mux *http.ServeMux
	// remote is remote access, when this instance has any. See remote.go.
	remote atomic.Pointer[remoteHolder]

	// book is what the panes' agents have said they spent. See spend.go.
	book *spend.Book

	// saveFailShown records that the windows have been told the timed layout
	// save is failing, so a save that fails every half minute is reported once
	// rather than every time, until one works again. It is a flag rather than
	// the error it was told: a failed save names the temporary file it could
	// not rename, which is a new name every time. Only the workspace goroutine
	// touches it.
	saveFailShown bool
	// legacyDirTold makes the notice about a leftover state directory go out
	// once a run.
	legacyDirTold sync.Once

	// push is what the paired devices are told of waits. See push.go.
	push pushState

	// gh is the GitHub panel's own state: whether an install or a login is
	// under way right now, and how to cancel it. See ghcli.go.
	gh ghState

	// convos is the phone chat view's live streams, one per pane that has
	// been opened by at least one client. See conversation.go.
	convos conversationHub
	// convoArmed is true while a re-read of the structured panes' conversations
	// is waiting to happen; see pushStructuredConversations.
	convoArmed atomic.Bool

	// preview is each agent pane's latest-reply preview, for the phone's
	// inbox row. See preview.go.
	preview previewCache
}

// UpdateView is a downloaded release as the interface shows it.
type UpdateView struct {
	Version string `json:"version"`
	Notes   string `json:"notes,omitempty"`
	URL     string `json:"url,omitempty"`
}

// SetUpdate records that a release has been staged and is ready to be applied
// by a restart, and has the windows told.
//
// Nothing else would tell them. A snapshot goes out when something changes,
// and a release is staged in the background, hours into a run, most likely
// while the agents sit waiting and nobody is touching the window -- which is
// then not told until something unrelated happens.
func (s *Server) SetUpdate(u *UpdateView) {
	s.update.Store(u)
	s.Wake()
}

// Update returns the staged release, or nil when there is none.
func (s *Server) Update() *UpdateView { return s.update.Load() }

// RecallView says the version this instance is running has been recalled: a
// known problem, found after it was published, not just "something newer
// exists" -- which is all UpdateView ever says. Upgrade, when the release
// notice names one, is the version to move to; otherwise the ordinary update
// path is the way out once a fix is published.
type RecallView struct {
	Version string `json:"version"`
	Reason  string `json:"reason"`
	Upgrade string `json:"upgrade,omitempty"`
}

// SetRecall records that the running version has been recalled, or clears it
// (nil) once the watcher finds it no longer listed -- moved off the version
// by an update, most likely -- and has the windows told, the same way
// SetUpdate does.
func (s *Server) SetRecall(r *RecallView) {
	s.recall.Store(r)
	s.Wake()
}

// Recall returns the running version's recall notice, or nil when it has
// none.
func (s *Server) Recall() *RecallView { return s.recall.Load() }

// Config is what the server is given by the program that starts it.
type Config struct {
	// Static is the front end the server serves: index.html at "/" and the
	// rest under "/assets/". The server does not know where it comes from, so
	// the program embeds it (see ui) and a test can give it a
	// directory. With none, the page answers that it has no front end.
	Static fs.FS
	// StaticRemote, when set, is what a window reached through the relay is
	// served in place of Static. The program sets it when Static is a folder
	// being developed in (FLOCKDECK_UI_DIR): files that change under a running
	// server are for the desk's own windows, and the relay's rules for what it
	// sends, and the compressed copies it keeps, stay those of the built-in
	// files.
	StaticRemote fs.FS
	// Keys is the key table: every action, its default binding and where it
	// belongs. The front end owns it, so the program hands it over (the server
	// does not import where it lives). With none, no action has a binding to
	// send, remap or check against.
	Keys keytable.Table
	// HelpJSON is what /help.json answers with: every help page, as HTML text, or
	// with tree true as nodes. The front end owns the pages, so the program
	// hands over the function. With none, the address answers that the pages
	// could not be rendered.
	HelpJSON func(tree bool) ([]byte, error)

	// OnQuit, OnRestart, OnDetach and OnLastClientGone are the server's
	// callbacks into the program (see the fields of the same names on Server).
	// They are given here, not assigned afterwards, because the server is
	// handling requests as soon as New returns and the fields are read without
	// a lock. A callback that must not act yet is gated by its owner.
	OnQuit           func()
	OnRestart        func()
	OnDetach         func()
	OnLastClientGone func()
}

// New starts a server for the workspace on a free loopback port.
func New(ws *workspace.Workspace, cfg Config) (*Server, error) {
	// Starts the read of git's version in the background; windows are told what
	// it came to (announceRadarSupport).
	radarSupport()
	// Read before anything is started, so that a mistake in the list ends the
	// run with a message and not a server that refuses everything.
	hosts, err := newHostAllow(os.Getenv(AllowedHostsEnv))
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen on loopback: %w", err)
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		ln.Close()
		return nil, fmt.Errorf("generate token: %w", err)
	}

	s := &Server{
		ws:           ws,
		static:       cfg.Static,
		staticRemote: cfg.StaticRemote,
		keys:         cfg.Keys,
		helpOnce:     onceByForm(cfg.HelpJSON),
		prefs:        store.LoadPrefs(),
		token:        hex.EncodeToString(raw),
		hosts:        hosts,
		links:        map[string]linkEntry{},
		spent:        map[string]linkFateEntry{},
		ln:           ln,
		clients:      map[*controlClient]bool{},
		cmds:         make(chan func(), 64),
		dirty:        make(chan struct{}, 1),
		asked:        make(chan struct{}, 1),
		gitNow:       make(chan struct{}, 1),
		closed:       make(chan struct{}),
		rp:           defaultRepaintHooks(),

		OnQuit:           cfg.OnQuit,
		OnRestart:        cfg.OnRestart,
		OnDetach:         cfg.OnDetach,
		OnLastClientGone: cfg.OnLastClientGone,

		linkLife:       windowLinkLife,
		loopDone:       make(chan struct{}),
		paneLookup:     paneLookup,
		usageRefresh:   usageRefresh,
		saveInterval:   layoutSaveInterval,
		pingInterval:   pingInterval,
		pingTimeout:    pingTimeout,
		gitEvery:       gitStatusInterval,
		graphTickEvery: graphTickInterval,
		conversations:  allConversations,
		book:           spend.NewBook(),
		convos:         newConversationHub(),
		preview:        newPreviewCache(),
	}

	// A terminal pane's last reply is the preview of the conversation the
	// server follows for it.
	s.ws.SetReplyLookup(func(id string) (workspace.LastReply, bool) {
		v, ok := s.preview.get(id)
		return workspace.LastReply{Text: v.Text, TS: v.TS, Kind: v.Kind}, ok
	})

	s.structuredPane = s.workspaceStructuredPane
	s.approvals.audit.file = approvalAuditFile
	s.approvals.deniedLog.file = approvalDeniedFile
	s.approvals.shownLog.file = approvalShownFile

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.Handle("/assets/", http.StripPrefix("/assets/", s.authFiles(s.staticFS(), s.staticRemoteFS())))
	mux.HandleFunc("/ws/control", s.handleControl)
	mux.HandleFunc("/ws/control-e2e", s.handleControlE2E)
	mux.HandleFunc("/ws/pty", s.handlePTY)
	mux.HandleFunc("/help.json", s.handleHelp)
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/open", s.handleOpen)
	mux.HandleFunc("/quit", s.handleQuit)
	mux.HandleFunc("/helpers/start", s.handleHelperStart)
	mux.HandleFunc("/helpers/stop", s.handleHelperStop)
	mux.HandleFunc("/helpers/open", s.handleHelperOpen)
	mux.HandleFunc("/window", s.handleWindow)
	mux.HandleFunc("/remote/reload", s.handleRemoteReload)
	mux.HandleFunc("/remote/artifacts/stop", s.handleArtifactsStop)
	mux.HandleFunc("/remote/approvals/stop", s.handleApprovalsStop)
	mux.HandleFunc("/remote/trust", s.handleRemoteTrust)
	mux.HandleFunc("/ws/artifacts", s.handleArtifacts)
	mux.HandleFunc("/ws/approvals", s.handleApprovals)
	mux.HandleFunc("/ws/sealed", s.handleSealed)
	s.mux = mux
	s.publishAccess()

	s.http = &http.Server{Handler: s.guardHosts(mux), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.http.Serve(ln) }()
	go s.runLoop()
	go s.pushLoop()
	go s.gitLoop()
	go s.announceRadarSupport()
	go s.usageLoop()
	go s.backgroundLoop()
	go s.saveLoop()
	go s.waitLoop()
	go s.conversationPollLoop()
	go cleanupAttachedImages(attachedImageMaxAge)
	s.installSpawnHandler()
	s.ws.SetRecordingEndedHook(func(_, why string) {
		s.notifyAll("A recording stopped: "+why, true)
	})
	s.ws.SetRecordingNoticeHook(func(_, text string) { s.notifyAll(text, true) })
	s.installContextHandler()
	s.installUsageHandler()
	s.installCloseHandler()
	s.installTeamHandlers()

	return s, nil
}

// URL is the address of the interface, including the token that authorises
// it, for somebody to open by hand: it is what a run without a window prints.
// A window this program opens is given WindowURL instead.
func (s *Server) URL() string {
	return fmt.Sprintf("http://%s/?t=%s", s.ln.Addr().String(), s.token)
}

// linkParam is the query parameter a one-time link is carried in.
const linkParam = "w"

// windowLinkLife is how long a link from WindowURL can be used for. A variable
// so a test need not wait it out; a server reads it once, as it is made.
var windowLinkLife = time.Minute

// WindowURL is an address for a window this program opens: a link that can
// be used once, within windowLinkLife, and that the page exchanges for the
// token, in a cookie, as it loads.
//
// The window used to be opened at URL, and the address a browser is started
// with stays on its command line for as long as it runs -- all day, for the
// window -- where any other user of the machine can read it, in ps or
// /proc/<pid>/cmdline. With the token from it, a program of theirs could open
// the control socket and drive every agent: a WebSocket client that is not a
// browser sends no Origin to be turned away for. A link that has been used, or
// has run out, opens nothing.
//
// The link is not put on a command line: the desktop window loads it
// directly (see appwindow), and a second launch asking over /window (see
// handleWindow) is handed it in the reply.
func (s *Server) WindowURL() string {
	link := rand.Text()
	until := time.Now().Add(s.linkLife)
	s.linkMu.Lock()
	s.links[link] = linkEntry{until: until}
	s.linkMu.Unlock()
	time.AfterFunc(s.linkLife, func() { s.expireLink(link) })
	return fmt.Sprintf("http://%s/?%s=%s", s.ln.Addr().String(), linkParam, link)
}

// linkEntry is what a link from WindowURL is worth until it is redeemed or
// runs out: when that happens.
type linkEntry struct {
	until time.Time
}

// redeemLink reports whether link is one WindowURL made that has been
// neither used nor run out, and uses it up.
func (s *Server) redeemLink(link string) bool {
	s.linkMu.Lock()
	e, ok := s.links[link]
	if ok {
		delete(s.links, link)
	}
	s.linkMu.Unlock()
	if !ok {
		return false
	}
	valid := time.Now().Before(e.until)
	if valid {
		s.recordFate(link, fateUsed)
	} else {
		s.recordFate(link, fateExpired)
	}
	return valid
}

// expireLink removes link once it has run out, for a link nobody ever
// loaded. It does nothing where link has already been redeemed: that path has
// already recorded its fate, and the two must not race each other over which.
func (s *Server) expireLink(link string) {
	s.linkMu.Lock()
	_, ok := s.links[link]
	if ok {
		delete(s.links, link)
	}
	s.linkMu.Unlock()
	if !ok {
		return
	}
	s.recordFate(link, fateExpired)
}

// clearLinks forgets every link still outstanding, as the server closes.
func (s *Server) clearLinks() {
	s.linkMu.Lock()
	s.links = map[string]linkEntry{}
	s.linkMu.Unlock()
}

// Addr returns the listening address.
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Token returns the per-run token.
func (s *Server) Token() string { return s.token }

// RestoreOpenProjects brings back, in the background, the projects that were
// open in a previous run besides the one this run was started on (see
// workspace.RestoreSession, which batches every pane of every one of them
// into one shared start rather than starting each project's in turn).
// reportErr, if not nil, is given whatever that could not read.
//
// It runs on the workspace's own goroutine, queued the moment the server
// exists, so it is safe alongside everything else the server does with the
// workspace from here on — but it does not hold up the caller: New has
// already returned, and the window is on its way up behind this call rather
// than behind its result. A dozen background projects, each with panes of
// its own to start, used to be restored before the window did anything at
// all; now the browser is already cold-starting while they come back, and a
// window that connects before they are done simply sees their tabs appear a
// moment later, the way a change made once the window is up always does.
func (s *Server) RestoreOpenProjects(reportErr func(error)) {
	s.do(func() {
		s.ws.RestoreSession()
		if err := s.ws.RestoreErrors(); err != nil && reportErr != nil {
			reportErr(err)
		}
		s.Wake()
	})
}

// Wake tells the server that workspace state changed and clients should be
// updated. It is safe to call from any goroutine and never blocks.
func (s *Server) Wake() {
	select {
	case s.dirty <- struct{}{}:
	default:
	}
}

// wakeAsked is Wake for a change a window asked for, which is worth telling the
// windows about sooner than the agents' own comings and goings.
func (s *Server) wakeAsked() {
	select {
	case s.asked <- struct{}{}:
	default:
	}
}

// pushLoop turns change notifications into state broadcasts.
//
// The interval is a rate limit rather than a delay: a change that arrives after
// a quiet moment goes out at once, and only the ones treading on its heels wait
// for it. Delaying every change instead put the interval on the end of every
// split, close, zoom and tab switch, which is the part of the interface a
// person is watching for. Nothing is lost by broadcasting early — each flag is
// a single slot, so a change made during the wait is still pending afterwards
// and gets a broadcast of its own.
//
// Which interval applies depends on what caused the change. Holding the agents'
// chatter to stateInterval is the whole point of having one; holding a
// split or a tab switch to it is not, and with several agents talking the wait
// would otherwise land on every one of them, since the chatter keeps the last
// broadcast recent. So a change somebody asked for is answered on its own, much
// shorter, floor.
func (s *Server) pushLoop() {
	var last time.Time
	for {
		asked := false
		// An asked-for change takes precedence over chatter pending at the
		// same moment, which a plain select would decide by coin toss.
		select {
		case <-s.closed:
			return
		case <-s.asked:
			asked = true
		default:
			select {
			case <-s.closed:
				return
			case <-s.asked:
				asked = true
			case <-s.dirty:
			}
		}
		if !s.holdTurn(asked, last) {
			return
		}
		last = time.Now()
		s.broadcastState()
	}
}

// holdTurn waits until a pending change may go out. It reports false if the
// server closed while it waited.
//
// A chatter wait is cut short by somebody asking for something part way
// through, which is the point of the whole arrangement: the wait exists to
// spare the window work it does not need, not to keep a person looking at a
// pane they have already closed.
func (s *Server) holdTurn(asked bool, last time.Time) bool {
	for {
		floor := stateInterval
		if asked {
			floor = askedInterval
		}
		wait := floor - time.Since(last)
		if wait <= 0 {
			return true
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
			return true
		case <-s.asked:
			timer.Stop()
			asked = true
		case <-s.closed:
			timer.Stop()
			return false
		}
	}
}

// gitStatusInterval is how often each pane's checkout is re-examined. Git is
// cheap here but not free, and uncommitted work does not appear that fast. It
// is a variable so that a test can make the poll too slow to be what it sees.
var gitStatusInterval = 15 * time.Second

// RefreshGitNow asks the git loop to re-examine the checkouts straight away.
// It is safe to call from any goroutine and never blocks; a request made while
// one is already pending is folded into it.
func (s *Server) RefreshGitNow() {
	select {
	case s.gitNow <- struct{}{}:
	default:
	}
}

// gitLoop keeps the per-pane git summaries current.
//
// Each refresh runs on a goroutine of its own. A refresh waits for every
// checkout it asked about, and one that hangs is waited on until its deadline:
// run here, that held back the next refresh of every other checkout too, so a
// commit made in one pane went uncounted in its header while an unrelated
// checkout was stuck. The workspace does not ask about a checkout still being
// read, so refreshes that overlap do not pile git processes onto the slow one.
func (s *Server) gitLoop() {
	tick := time.NewTicker(s.gitEvery)
	defer tick.Stop()
	// Fill them in shortly after startup rather than making the first window
	// wait fifteen seconds for a branch label.
	first := time.After(750 * time.Millisecond)
	for {
		select {
		case <-s.closed:
			return
		case <-first:
			s.refreshShownGit()
		case <-s.gitNow:
			s.refreshShownGit()
		case <-tick.C:
			// Nothing is reading the branch labels while every window is
			// closed, and a detached run can sit like that for hours: polling
			// git over every checkout the whole time buys nobody anything.
			// A window that opens asks for a refresh of its own.
			if s.ClientCount() == 0 {
				continue
			}
			s.refreshShownGit()
		}
	}
}

// refreshShownGit refreshes the checkouts of the panes on screen: those on the
// tabs of the project being shown, which are the only pane headers a window
// draws. The panes of the other open projects are read when their project is
// brought on screen (see snapshot) and when the overview of every pane opens
// (see listAgents), which are the only places they are shown.
func (s *Server) refreshShownGit() {
	s.do(func() {
		var ids []string
		for _, t := range s.ws.VisibleTabs() {
			ids = append(ids, t.Tree.Panes()...)
		}
		s.gitReads.Add(1)
		go func() {
			defer s.gitReads.Add(-1)
			s.ws.RefreshGitOf(s.do, ids)
		}()
	})
}

// usageRefresh is how often a snapshot is rebuilt while a window is open, so
// that each pane's CPU and memory are read again. It matches how often the
// session package reads the process table at most; a variable so a test need
// not wait it out.
var usageRefresh = 5 * time.Second

// usageLoop has the snapshot rebuilt on a timer while a window is open.
//
// A pane's figures are read only as a snapshot is built, and a snapshot is
// otherwise built only when something changes. An agent that had just stopped
// was sent as idle with its fifteen-second CPU average still high, and nothing
// built another: its header showed that share, marked hot, for as long as the
// rest of the workspace stayed quiet. A rebuild whose rounded figures draw the
// same as before is not sent (see shownUsage), so this costs a snapshot and a
// comparison every few seconds, and sends only what a window would draw
// differently.
func (s *Server) usageLoop() {
	tick := time.NewTicker(s.usageRefresh)
	defer tick.Stop()
	for {
		select {
		case <-s.closed:
			return
		case <-tick.C:
			if s.ClientCount() > 0 {
				s.Wake()
			}
		}
	}
}

// layoutSaveInterval is how often every open project's layout is written while
// the app runs. A variable so a test need not wait it out; a server reads it
// once, as it is made, into Server.saveInterval.
var layoutSaveInterval = 30 * time.Second

// saveLoop writes every open project's layout on a timer.
//
// Layouts were written only as the app stopped, as a project closed, and as a
// window detached or reloaded. A run that was killed, crashed or lost its
// machine to a power cut came back as the layout it had started with: every
// tab opened, pane split and agent spawned since was gone, which is exactly
// the work a restore is there to bring back. A layout that has not changed is
// not rewritten (store.writeAtomic compares first), so a quiet workspace costs
// an encoding and a comparison per project.
//
// Which projects are open is left to the save at the end, as it always was.
// A -new run puts back the list it skipped only once that save has been
// made, and a list written here in between would be all a crash left of it.
func (s *Server) saveLoop() {
	tick := time.NewTicker(s.saveInterval)
	defer tick.Stop()
	for {
		select {
		case <-s.closed:
			return
		case <-tick.C:
			s.do(s.saveLayouts)
		}
	}
}

// saveLayouts is one turn of saveLoop, run on the workspace goroutine.
//
// Work queued before the server closed can still be run after it, and by then
// the app is saving for the last time and closing the panes on another
// goroutine. A save here would be reading the workspace while that one tore
// it down, for layouts the last save writes anyway, so it stands aside.
func (s *Server) saveLayouts() {
	select {
	case <-s.closed:
		return
	default:
	}
	// A save that keeps failing — a state folder that cannot be written to,
	// a disk with no room left — used to be heard of only as the app stopped,
	// on a terminal the window had long since hidden. The windows are told
	// while there is still something to be done about it: once when it starts
	// failing, and again if it fails after having worked. It counts as told
	// only if a window was there to be told.
	err := s.ws.SaveLayouts()
	s.tellKept()
	if err == nil {
		s.saveFailShown = false
		return
	}
	if !s.saveFailShown && s.ClientCount() > 0 {
		s.notifyAll("The layout could not be saved, and it is tried again every half minute; if this goes on, check that the disk has room and that Flockdeck's state folder can be written to: "+err.Error(), true)
		s.saveFailShown = true
	}
}

// tellKept tells the windows about every state file moved aside — one a save
// could not read, one that was damaged, or a layout a newer build saved — which
// is the first they hear of it: the project whose layout it was came up on one
// fresh tab at start, with nothing to say why, and the user's tabs were a file
// with a new name. Each is told once, and only once a window is there to be
// told; until then the store holds on to them.
func (s *Server) tellKept() {
	if s.ClientCount() == 0 {
		return
	}
	for _, k := range store.TakeKept() {
		s.notifyAll(k.Sentence(), true)
	}
	s.legacyDirTold.Do(func() {
		if msg := store.LegacyDirNotice(); msg != "" {
			s.notifyAll(msg, true)
		}
	})
}

// authorised reports whether a request carries the token, either as the query
// parameter used on first load or as the cookie set from it — or came through
// the relay, which is authorisation of another kind (see remote.go).
func (s *Server) authorised(r *http.Request) bool {
	if fromRemote(r) {
		return true
	}
	if t := r.URL.Query().Get("t"); t != "" && s.tokenMatches(t) {
		return true
	}
	if c, err := r.Cookie(s.cookieName()); err == nil {
		return s.tokenMatches(c.Value)
	}
	return false
}

func (s *Server) tokenMatches(t string) bool {
	return subtle.ConstantTimeCompare([]byte(t), []byte(s.token)) == 1
}

// handleIndex serves the page, promoting a token in the URL, or a one-time
// link from WindowURL, to a cookie holding the token, so that later requests
// from the page carry it automatically.
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	link := r.URL.Query().Get(linkParam)
	linked := link != "" && s.redeemLink(link)
	if !linked && !s.authorised(r) {
		if link != "" {
			// A link was given and was no good: say why, in the house style,
			// rather than the bare refusal below -- which is for a load that
			// named no link at all, and is not worth explaining further.
			s.serveLinkGone(w, r, link)
			return
		}
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	// Only a token that is actually ours is promoted. The request may have
	// been authorised by an existing cookie while carrying a stale `t` from a
	// bookmarked URL of an earlier run, and storing that would replace a
	// working cookie with one that no longer opens anything. A window reloaded
	// at a link it has already used is let in by its cookie in the same way.
	if linked || s.tokenMatches(r.URL.Query().Get("t")) {
		http.SetCookie(w, &http.Cookie{
			Name:     s.cookieName(),
			Value:    s.token,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
		})
	}

	data, err := fs.ReadFile(s.staticFor(r), "index.html")
	if err != nil {
		http.Error(w, "missing front end", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	// Nothing frames this page legitimately, locally or through the relay. A
	// page on another local port could, though -- it counts as the same site,
	// so the cookie goes with the request -- and then lay a decoy over the
	// window to have the person click Quit or type into an agent for it. The
	// sockets refuse such a page; this keeps it from borrowing the window.
	// Through the relay there is no cookie of this server's own to ride on --
	// the tunnel is what authorises a request there -- so nothing legitimate
	// frames this page at all, and the policy says so outright.
	csp := "frame-ancestors 'self'"
	if fromRemote(r) {
		csp = "frame-ancestors 'none'"
	}
	w.Header().Set("Content-Security-Policy", csp)
	_, _ = w.Write(data)
}

// staticFS is the front end, or an empty file system when none was given.
func (s *Server) staticFS() fs.FS {
	if s.static == nil {
		return emptyStatic{}
	}
	return s.static
}

// staticRemoteFS is the front end for windows reached through the relay.
func (s *Server) staticRemoteFS() fs.FS {
	if s.staticRemote != nil {
		return s.staticRemote
	}
	return s.staticFS()
}

// staticFor is the front end the request is served.
func (s *Server) staticFor(r *http.Request) fs.FS {
	if fromRemote(r) {
		return s.staticRemoteFS()
	}
	return s.staticFS()
}

// emptyStatic has no files.
type emptyStatic struct{}

func (emptyStatic) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

// authFiles serves embedded assets to authorised requests.
func (s *Server) authFiles(local, remote fs.FS) http.Handler {
	localFiles, remoteFiles := http.FileServer(http.FS(local)), http.FileServer(http.FS(remote))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.authorised(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		// The page names these assets without a version in the path, and the
		// window keeps a browser profile of its own from one run to the next,
		// so a cached app.js would outlive the binary it came with and be left
		// talking to an upgraded server. Embedded files carry no modification
		// time for the browser to revalidate against either, and fetching them
		// again over loopback costs nothing.
		w.Header().Set("Cache-Control", "no-store")
		// Through the relay the window is often a phone on a metered link, and
		// no-store means every page load fetches the front end again: a
		// megabyte of script, most of it the terminal emulator. Script and
		// styles compress to a fraction, so they are sent that way when the
		// browser says it can take it. Over loopback it would buy nothing.
		if fromRemote(r) && acceptsGzip(r) && compressible(r.URL.Path) {
			name := r.URL.Path
			if data, ok := gzipped(name, func() ([]byte, error) { return fs.ReadFile(remote, name) }); ok {
				if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
					w.Header().Set("Content-Type", ct)
				}
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Set("Vary", "Accept-Encoding")
				_, _ = w.Write(data)
				return
			}
		}
		if fromRemote(r) {
			remoteFiles.ServeHTTP(w, r)
			return
		}
		localFiles.ServeHTTP(w, r)
	})
}

// compressible reports whether a file is text worth gzipping. An image is
// compressed already.
func compressible(name string) bool {
	switch path.Ext(name) {
	case ".js", ".mjs", ".css", ".html", ".json", ".svg":
		return true
	}
	return false
}

// acceptsGzip reports whether a request says it can take a gzipped reply. A
// coding given a quality of zero -- "gzip;q=0" -- is one the client refuses.
func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		for _, p := range strings.Split(params, ";") {
			k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
			if q, err := strconv.ParseFloat(strings.TrimSpace(v), 64); strings.EqualFold(k, "q") && err == nil && q == 0 {
				return false
			}
		}
		return true
	}
	return false
}

// gzippedAssets holds what has been compressed, by key. Everything given to it
// is compiled in and never changes -- the assets, the help pages -- so each is
// compressed once, on its first request through the relay, and the answer kept
// for the life of the process.
var gzippedAssets sync.Map

// gzipped returns what load gives, gzipped, compressing it the first time key
// is asked for. It reports false when there is nothing to load.
func gzipped(key string, load func() ([]byte, error)) ([]byte, bool) {
	if data, ok := gzippedAssets.Load(key); ok {
		return data.([]byte), true
	}
	plain, err := load()
	if err != nil {
		return nil, false
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = zw.Write(plain)
	if zw.Close() != nil {
		return nil, false
	}
	gzippedAssets.Store(key, buf.Bytes())
	return buf.Bytes(), true
}

// Close shuts the server down. It does not return until every control
// connection's own goroutines have too -- see connWG -- so that nothing is
// left reading a package variable a caller (a test, above all) is about to
// reassign the moment Close returns.
func (s *Server) Close() error {
	// Closing s.closed under s.mu, the same lock handleControl's own
	// registration takes to check it before adding to connWG, is what makes
	// Wait below safe: sync.WaitGroup forbids a positive Add racing a Wait
	// that could see zero, and every connection that could still add after
	// this point instead sees s.closed and never does.
	s.mu.Lock()
	s.once.Do(func() { close(s.closed) })
	s.mu.Unlock()
	s.clearLinks()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := s.http.Shutdown(ctx)
	connsDone := make(chan struct{})
	go func() {
		s.connWG.Wait()
		close(connsDone)
	}()
	select {
	case <-connsDone:
	case <-time.After(5 * time.Second):
		// A connection that will not close within this is a bug of its own,
		// but it is a hang worth reporting rather than one worth causing:
		// Close still returns, as it always has, rather than blocking a real
		// shutdown forever over one stuck goroutine.
		fmt.Fprintln(os.Stderr, "flockdeck: a control connection was still running 5s after Close")
	}
	return err
}

// BaseURL is the address without the token, for the health and control
// endpoints a second launch uses.
func (s *Server) BaseURL() string { return "http://" + s.ln.Addr().String() }

// pid is the running process id, reported by the health endpoint.
func pid() int { return os.Getpid() }

// queryEscape percent-encodes a query parameter value.
func queryEscape(s string) string { return url.QueryEscape(s) }

// ClientCount reports how many windows are currently connected.
func (s *Server) ClientCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.clients)
}

// onceByForm calls f the first time each form is asked for and keeps the
// answer, or says the pages could not be had when there is no f.
func onceByForm(f func(tree bool) ([]byte, error)) func(bool) ([]byte, error) {
	if f == nil {
		return func(bool) ([]byte, error) { return nil, errors.New("no help pages were given") }
	}
	html, tree := sync.OnceValues(func() ([]byte, error) { return f(false) }), sync.OnceValues(func() ([]byte, error) { return f(true) })
	return func(t bool) ([]byte, error) {
		if t {
			return tree()
		}
		return html()
	}
}
