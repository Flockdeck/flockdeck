// Command flockdeck is the IDE's host.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jmwri/flockdeck/docs/releases"
	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/autostart"
	"github.com/jmwri/flockdeck/ide/internal/checks"
	"github.com/jmwri/flockdeck/ide/internal/claude"
	"github.com/jmwri/flockdeck/ide/internal/daily"
	"github.com/jmwri/flockdeck/ide/internal/debug"
	"github.com/jmwri/flockdeck/ide/internal/desk"
	"github.com/jmwri/flockdeck/ide/internal/diskroom"
	"github.com/jmwri/flockdeck/ide/internal/doctor"
	"github.com/jmwri/flockdeck/ide/internal/endsession"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/history"
	"github.com/jmwri/flockdeck/ide/internal/hostctl"
	"github.com/jmwri/flockdeck/ide/internal/hostlog"
	"github.com/jmwri/flockdeck/ide/internal/keys"
	"github.com/jmwri/flockdeck/ide/internal/limit"
	"github.com/jmwri/flockdeck/ide/internal/lsp"
	"github.com/jmwri/flockdeck/ide/internal/memguard"
	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/internal/provider/filestore"
	"github.com/jmwri/flockdeck/ide/internal/provider/httpprobe"
	"github.com/jmwri/flockdeck/ide/internal/provider/mlxasm"
	"github.com/jmwri/flockdeck/ide/internal/provider/ollama"
	"github.com/jmwri/flockdeck/ide/internal/push"
	"github.com/jmwri/flockdeck/ide/internal/redact"
	"github.com/jmwri/flockdeck/ide/internal/review"
	"github.com/jmwri/flockdeck/ide/internal/runs"
	"github.com/jmwri/flockdeck/ide/internal/settings"
	"github.com/jmwri/flockdeck/ide/internal/spawn"
	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/internal/statenotice"
	"github.com/jmwri/flockdeck/ide/internal/templates"
	"github.com/jmwri/flockdeck/ide/internal/term"
	"github.com/jmwri/flockdeck/ide/internal/testrun"
	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/internal/update"
	meter "github.com/jmwri/flockdeck/ide/internal/usage"
	"github.com/jmwri/flockdeck/ide/internal/vcs"
	"github.com/jmwri/flockdeck/ide/internal/webui"
	"github.com/jmwri/flockdeck/ide/internal/whatsnew"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
	"github.com/jmwri/flockdeck/internal/guard"
	"github.com/jmwri/flockdeck/internal/selfupdate"
)

// version is set by the linker.
var version = "dev"

const usage = `usage: flockdeck [<command>]

Open and run:
  (no command)               open Flockdeck: the desktop app, or the browser
                             without it, starting it if needed
  start                      start Flockdeck in the background, and open nothing
  serve [--addr <address>]   run Flockdeck in this shell; it prints the address
                             to open
  autostart on|off|status    start Flockdeck in the background when you sign in

Check and update:
  doctor [--json]            check this machine and say what to fix
  update [--check] [--version <tag>]
                             install the latest release, or say if there is one
  version                    print the version

Remote access:
  remote <command>           turn remote access on and off, and pair, verify
                             and revoke devices; flockdeck remote -h lists them

Used by Claude Code:
  hook                       receive a Claude Code hook event
  mcp                        give a Claude session the tools to start helpers

Run flockdeck <command> -h for a command's flags.

` + exitCodesText + `
doctor exits 1 when a check fails. serve exits 3 when a host is already
running for this user.
`

// served is given the host's API as serve makes it. A test serves remote
// devices' connections on it, as the tunnel does.
var served = func(*api.Server) {}

// stopSignals end the host in order, so that its terminals are closed. SIGHUP
// is what a closed console or a dropped ssh connection sends.
var stopSignals = []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	// With no command the program starts the host if needed and opens the
	// window, or the browser.
	if len(args) == 0 {
		dropOwnConsole()
		return realLauncher().launch(ctx, stderr)
	}
	switch args[0] {
	case "start":
		dropOwnConsole()
		return realLauncher().background(ctx, stderr)
	case "autostart":
		return autostartCommand(args[1:], stdout, stderr)
	case "doctor":
		return doctorCommand(ctx, args[1:], stdout, stderr)
	case "serve":
		code, again := serve(ctx, args[1:], stdout, stderr)
		if again != nil {
			// Everything the host held is let go by now, its lock included.
			if err := again(); err != nil {
				fmt.Fprintln(stderr, "flockdeck: could not start again:", err)
				return 1
			}
		}
		return code
	case "statusline":
		return claude.RunStatusLine(ctx, args[1:], stdin, stdout, stderr)
	case "mcp":
		return spawn.RunMCP(ctx, args[1:], stdin, stdout, stderr)
	case "hook":
		// A hook that cannot reach the host exits 0 and says nothing, so
		// Claude is never blocked. Only a device's answer is printed.
		claude.RunHook(ctx, args[1:], stdin, stdout)
		return 0
	case "remote":
		return remote(ctx, args[1:], stdin, stdout, stderr)
	case "update":
		return updateCommand(ctx, args[1:], stdout, stderr)
	case fetchAppCommand:
		return fetchApp(ctx)
	case "version", "--version", "-version":
		fmt.Fprintln(stdout, version)
		return 0
	case "help", "-h", "-help", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "flockdeck: there is no command %q. Run flockdeck -h for the list.\n", args[0])
	return exitUsage
}

const serveUsage = `usage: flockdeck serve [--addr <address>]

Runs Flockdeck in this shell until Ctrl+C, and prints the address to open
with its token. Use it on a machine with no screen, or to see its log.
It exits 3, and prints the address without the token, when Flockdeck is
already running for this user.
`

// exitHostRunning is serve's exit code when a host already runs for this
// user. ide/build/linux/flockdeck.service counts it as a clean stop, so that
// systemd does not start the unit again and again while a host started some
// other way (flockdeck start at sign-in, the window) runs.
const exitHostRunning = 3

// serve runs the host. again, when it is not nil, is to be called after
// serve has returned: it applies a staged update and starts the host anew.
func serve(ctx context.Context, args []string, stdout, stderr io.Writer) (code int, again func() error) {
	fs := flags("serve", serveUsage, stderr)
	addr := fs.String("addr", "127.0.0.1:0", "the `address` and port to listen on, on this machine only; port 0 picks a free one")
	if help(args, stdout, fs, serveUsage) {
		return exitOK, nil
	}
	if err := fs.Parse(args); err != nil {
		return exitUsage, nil
	}
	if fs.NArg() > 0 {
		return usageError(stderr, "serve", fmt.Sprintf("serve takes no argument %q", fs.Arg(0))), nil
	}
	// What the host says on stderr is kept where others may read it, in the
	// journal of a Linux service say, so it is redacted as the log file is.
	stderr = redact.Writer(stderr)
	fail := func(err error) (int, func() error) {
		sayError(stderr, err)
		return 1, nil
	}
	dir, err := state.Dir()
	if err != nil {
		return fail(err)
	}
	// Held before anything is read from the state directory, and let go after
	// everything else has stopped.
	release, err := state.LockHost(dir)
	if errors.Is(err, state.ErrHostRunning) {
		sayError(stderr, err)
		if info, err := state.ReadHost(dir); err == nil {
			// Without the token: this output may be a log others can read.
			fmt.Fprintf(stderr, "flockdeck: it is listening at http://%s/. To open it, run flockdeck with no command.\n", info.Addr)
		}
		return exitHostRunning, nil
	}
	if err != nil {
		return fail(err)
	}
	defer release()
	// Closed last, once the host has stopped.
	stopped := make(chan struct{})
	defer close(stopped)
	// A window may start this host again by itself from now on.
	_ = desk.ClearQuit(dir)
	// No other host can be writing: what a crash cut short goes.
	state.SweepTemps(dir, time.Hour)
	kept, restarted := takeHandover(dir)
	if restarted {
		*addr = kept.Addr
	}
	// Signing out or shutting down stops the host as a signal does.
	ctx, endSession := context.WithCancel(ctx)
	defer endSession()
	// Its hidden window takes a while to make, and is not needed to answer.
	go func() {
		defer guard.Recover("watching for sign-out and shutdown")
		if err := endsession.Watch(endSession, stopped); err != nil {
			sayError(stderr, err)
		}
	}()
	// Run after the host has stopped: a window leaves a signalled host
	// stopped, as it does one quit from Settings.
	defer quitIfSignalled(ctx, dir)
	ctx, end := context.WithCancel(ctx)
	defer end()
	ln, err := listenLoopback(*addr)
	if err != nil {
		if taken(err, *addr) {
			sayError(stderr, err)
			fmt.Fprintln(stderr, "flockdeck: pick another port with --addr, or leave --addr out to use a free one.")
			return 1, nil
		}
		return fail(err)
	}
	defer ln.Close()
	machine := machineName()
	logOut := stderr
	hostLog, err := hostlog.Open(dir)
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck: no log file:", err)
		hostLog = nil
	} else {
		defer hostLog.Close()
		logOut = hostLog.Beside(stderr)
	}
	logger := log.New(logOut, "flockdeck: ", log.LstdFlags)
	guard.SetLog(logger)
	// What the state directory's disk refuses, full or read-only, is said
	// once to the log and to every window, and again when it takes writes.
	room := diskroom.New(dir, logger)
	devices := trust.Open(trust.Options{Dir: dir, Machine: machine, Log: logger, Disk: room})
	defer devices.Close()
	host := api.New(api.Options{Version: version, Machine: machine, Log: logger, Token: kept.Token, OnForbidden: devices.Forbidden})
	room.Tell(func(n proto.HostNotice) { host.Broadcast("host.notice", n) })
	served(host)
	files.Protect(dir)
	projects, err := files.OpenProjects(dir)
	if err != nil {
		return fail(err)
	}
	prefs := settings.Register(host, projects)
	local, err := openHistory(dir, prefs, logger, room)
	if err != nil {
		return fail(err)
	}
	history.Register(host, local, projects.Checkout)
	watcher := files.Register(host, projects, local)
	// The watcher and the sweep write to the state folder, so the host waits
	// for them to stop before it returns.
	background, stopBackground := context.WithCancel(ctx)
	var running sync.WaitGroup
	defer running.Wait()
	defer stopBackground()
	running.Go(func() { guard.Loop(background, "watching files", watcher.Run) })
	// The watcher sees the folders a client has open; a sweep finds a change
	// made anywhere in an open checkout.
	running.Go(func() {
		guard.Loop(background, "sweeping open checkouts for changes", func(ctx context.Context) { local.SweepEach(ctx, watcher.Dirs, watcher.Watching) })
	})
	files.RegisterReveal(host, projects, trust.IsLocal, files.ShowInFolder)
	statenotice.Register(host, statenotice.New(dir), trust.IsLocal, files.ShowInFolder)
	files.RegisterTodos(host, projects, func() []string { s, _ := prefs.Get(); return s.Todo })
	hostctl.Register(host, version, hostLog)
	terms := term.NewManager()
	defer terms.CloseAll()
	term.Register(host, terms, projects.Checkout)
	vcs.Register(host, projects.Checkout, local, projects, devices.Record)
	shelves := vcs.OpenShelves(dir)
	projects.WhenForgotten(shelves.Forget)
	vcs.RegisterShelf(host, projects.Checkout, local, shelves)
	servers := lsp.New(lsp.Options{Resolve: projects.Folder, Broadcast: host.Broadcast, Log: logger})
	defer servers.Close()
	// The language servers hear of a change the watcher sees as it sees it.
	watcher.Also(servers.FilesChanged)
	lsp.Register(host, servers)
	runner, err := checks.Open(dir, host.Broadcast, logger)
	if err != nil {
		return fail(err)
	}
	defer runner.Close()
	// A project dropped while the host was not running, and each one dropped
	// from now on, takes its allowance and its runs' logs with it.
	forgetChecks := func(string) {
		if err := runner.Forget(projects.Known); err != nil {
			logger.Printf("checks: forgetting removed projects: %v", err)
		}
	}
	forgetChecks("")
	projects.WhenForgotten(forgetChecks)
	checks.Register(host, runner, projects.Checkout, devices.Record)
	checks.RegisterMerge(host, runner, projects.Checkout, devices.Record, local)
	drafts, err := review.Open(dir)
	if err != nil {
		return fail(err)
	}
	review.Register(host, drafts, projects.Checkout, host.Broadcast)
	removals := &vcs.Removals{}
	drafts.Follow(removals, logger.Printf)
	self, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	pushes := push.New(devices, logger)
	// Before devices.Close: a push that ends reads and may change the list.
	defer pushes.Close()
	push.Register(host, pushes)
	// Whether Anthropic has run out: a turn that ended on a limit, or a
	// status line window at 100%.
	limits := limit.New(limit.Options{Changed: func(l proto.Limits) {
		host.Broadcast("limits.changed", l)
	}})
	book, err := meter.Open(dir, func(event string, data any) {
		host.Broadcast(event, data)
		if u, ok := data.(proto.Usage); ok {
			limits.Windows(u.Windows)
		}
	})
	if err != nil {
		return fail(err)
	}
	meter.Register(host, book)
	apiKeys, err := keys.Open(dir)
	if err != nil {
		return fail(err)
	}
	keys.Register(host, apiKeys, func(id string) error { _, err := projects.Get(id); return err }, devices.Record)
	roles, err := spawn.OpenRoles(dir)
	if err != nil {
		return fail(err)
	}
	// Flockdeck runs the Ollama server of a local provider itself, on a port
	// of its own, and stops it as the host stops.
	ollamaServers := ollama.ForProviders(ollama.Options{
		Program: ollama.Find, Memory: ollama.SystemMemory{}, TrayURL: "http://127.0.0.1:11434", LoadTimeout: 10 * time.Minute,
	}, filepath.Join(dir, "downloads"), func(st proto.ProviderStatus) { host.Broadcast("provider.status", st) }, logger)
	defer ollamaServers.Close()
	// mlx-asm, which the user builds, likewise on a port of its own.
	mlxasmServers := mlxasm.ForProviders(mlxasm.Options{}, func(st proto.ProviderStatus) { host.Broadcast("provider.status", st) })
	defer mlxasmServers.Close()
	providers, err := provider.New(provider.Options{
		Store: filestore.In(dir), Probe: httpprobe.New(), Ollama: ollamaServers, MLXASM: mlxasmServers,
		NamedBy: func(id string) []string { return provider.NamedBy(id, projects.List(), roles.List()) },
	})
	if err != nil {
		return fail(err)
	}
	provider.Register(host, providers, projects, devices.Record)
	ollamaServers.Resume(providers.Find)
	team, err := spawn.Open(spawn.Options{StateDir: dir, Roles: roles, Project: projects.Get, Broadcast: host.Broadcast, Log: logger, Made: local.MadeBy, Providers: providers, Disk: room})
	if err != nil {
		return fail(err)
	}
	sessions, err := claude.New(claude.Options{
		Team:      team,
		Keys:      apiKeys.Env,
		Providers: providers,
		Limits:    limits,
		StateDir:  dir, Projects: projects, Terminals: claude.Hosted(terms),
		Self: self, Endpoint: "http://" + ln.Addr().String() + claude.HookPath,
		Log: logger, Status: book, History: local, Disk: room,
		// A setting that cannot be read asks, as it does by default.
		Memory: memguard.New(memguard.System{}, func() bool { s, err := prefs.Get(); return err != nil || s.MemoryAsk }),
		Broadcast: func(event string, data any) {
			host.Broadcast(event, data)
			pushes.Observe(event, data)
			// An ended session's usage goes with it; one that only exited
			// can be restarted and keeps it.
			if e, ok := data.(proto.SessionExited); ok && e.Ended {
				book.Forget(e.ID)
			}
		},
	})
	if err != nil {
		return fail(err)
	}
	// A limit the person clears is cleared from the sessions that ran into it,
	// so the next host does not bring it back.
	// A session that ran out stops saying so once its reset time has come.
	limits.Ended(sessions.UsageReset)
	limit.Register(host, limits, sessions.LimitCleared)
	// However the host stops, the sessions running then start again with the
	// next host. Stop is told as the stop begins, so a session's process that
	// the system ends meanwhile is not taken for one that ended on its own,
	// and again before the terminals close.
	context.AfterFunc(ctx, sessions.Stop)
	defer sessions.Stop()
	projects.WhenForgotten(sessions.ForgetProject)
	claude.Register(host, sessions)
	team.Bind(sessions)
	spawn.Register(host, team, devices.Record)
	templateBook, err := templates.Open(templates.File(filepath.Join(dir, "templates.json")))
	if err != nil {
		return fail(err)
	}
	templates.Register(host, templateBook, host.Broadcast)
	runBook, err := runs.Open(runs.File(filepath.Join(dir, "runs.json")))
	if err != nil {
		return fail(err)
	}
	// A project dropped while the host was not running, and each one dropped
	// from now on, takes its configurations with it.
	if err := runBook.Forget(projects.Known); err != nil {
		logger.Printf("runs: forgetting removed projects: %v", err)
	}
	projects.WhenForgotten(func(string) {
		if err := runBook.Forget(projects.Known); err != nil {
			logger.Printf("runs: forgetting a removed project: %v", err)
		}
	})

	runs.Register(host, runBook, runs.Deps{
		Resolve: projects.Checkout, Folder: files.Folder, Terminals: term.Runner{M: terms},
		Record: devices.Record, Broadcast: host.Broadcast,
	})
	breakpoints, err := debug.OpenBreakpoints(debug.BreakpointFile(filepath.Join(dir, "breakpoints.json")))
	if err != nil {
		return fail(err)
	}
	if err := breakpoints.Forget(projects.Known); err != nil {
		logger.Printf("debug: forgetting removed projects: %v", err)
	}
	projects.WhenForgotten(func(string) {
		if err := breakpoints.Forget(projects.Known); err != nil {
			logger.Printf("debug: forgetting a removed project: %v", err)
		}
	})
	debugger := debug.New(debug.Deps{
		Runs: runBook, Breakpoints: breakpoints, Resolve: projects.Checkout, Folder: files.Folder,
		Terminals: term.Runner{M: terms}, Record: devices.Record, Broadcast: host.Broadcast, Log: logger,
		JSDebug: func() ([]string, error) {
			s, err := prefs.Get()
			if err != nil {
				return nil, err
			}
			return debug.FindJSDebug(s.Debug.JSDebug, exec.LookPath)
		},
	})
	defer debugger.Close()
	projects.WhenForgotten(func(string) { debugger.Forget(projects.Known) })
	debug.Register(host, debugger)
	tests := testrun.New(testrun.Deps{
		Runs: runBook, Resolve: projects.Checkout, Folder: files.Folder, Programs: testrun.Exec{},
		Record: devices.Record, Broadcast: host.Broadcast, Log: logger,
	})
	defer tests.Close()
	projects.WhenForgotten(func(string) { tests.Forget(projects.Known) })
	testrun.Register(host, tests)
	host.Handle("team.setSpawnAsk", api.Func(func(ctx context.Context, _ *api.Conn, p proto.SpawnAskParams) (proto.Project, error) {
		project, err := projects.SetSpawnAsk(p.ProjectID, p.Ask)
		if err == nil {
			action := "spawn_unasked"
			if p.Ask {
				action = "spawn_ask"
			}
			devices.Record(ctx, action, project.Name)
		}
		return project, err
	}))
	refs := vcs.RegisterWorktrees(host, projects.Checkout, sessions.RunningIn, removals, devices.Record)
	go guard.Loop(ctx, "watching branches and worktrees", refs.Run)
	vcs.RefreshIndexWhen(func(dir string) bool { return sessions.QuietIn(dir) && !local.GitBusy(dir) })
	var restart atomic.Bool
	selfupdate.Sweep(self)
	count := func() (open, working int) {
		for _, s := range sessions.List() {
			switch s.State {
			case proto.StateExited:
			case proto.StateStarting, proto.StateWorking, proto.StateWaiting:
				open, working = open+1, working+1
			default:
				open++
			}
		}
		return open, working
	}
	var updates hostctl.Updates
	updater := update.New(update.Options{
		Dir: filepath.Join(dir, "update"), Current: version, Exe: self, Log: logger,
		Sessions: count,
		Restart:  func() { restart.Store(true); end() },
		Changed:  func() { updates.Notify(host, version) },
	})
	updates = hostctl.Updates{
		Updater: updater, Sessions: count, Local: trust.IsLocal, Record: devices.Record,
		// Marked first, so that an open window leaves the host stopped.
		Quit: func() { _ = desk.MarkQuit(dir); end() },
	}
	hostctl.RegisterUpdates(host, version, updates)
	starts, startsErr := openAutostart(dir, self)
	if startsErr != nil {
		logger.Printf("autostart: %v", startsErr)
	} else {
		if addsItself(self, version) {
			if err := starts.Started(); err != nil {
				logger.Printf("autostart: %v", err)
			}
		}
		autostart.Register(host, starts, trust.IsLocal, devices.Record)
	}
	checked := sharedSources(dir, starts, startsErr)
	checked.Claude = claudeOnPath(func(ctx context.Context) proto.ClaudeStatus { return sessions.Account(ctx, "") })
	checked.Host = runningHost(ln.Addr().(*net.TCPAddr).Port)
	checked.Updater = hostUpdates{updater: updater, settings: prefs.Get}
	checked.Background = backgroundWork{}
	checked.Workspace = workspace{list: func() ([]proto.Project, error) { return projects.List(), nil }, keys: apiKeys.Env}
	doctor.Register(host, version, checked)
	whatsnew.Register(host, version, whatsnew.Files{FS: releases.Notes})
	go guard.Loop(ctx, "the daily update check", func(ctx context.Context) {
		hostctl.Daily(ctx, updater,
			func() bool { s, _ := prefs.Get(); return s.UpdateCheck },
			func(v string) {
				host.Broadcast("host.notice", proto.HostNotice{Kind: proto.NoticeUpdateReady, Message: "Flockdeck " + v + " is ready to install"})
			})
	})
	mux := http.NewServeMux()
	mux.Handle(claude.HookPath, sessions)
	mux.Handle(spawn.Path, team.Handler(sessions.Token()))
	mux.HandleFunc(claude.StatusLinePath, sessions.StatusLine)
	mux.Handle(proto.WSPath, host)
	// Proves to a window or the launcher that this is the host host.json names.
	mux.Handle(state.ProofPath, state.ProofHandler(host.Token()))
	mux.Handle("/", webui.Handler())
	for _, aside := range statefile.SetAside() {
		logger.Printf("a state file could not be read: it was moved to %s, and the host started without it", aside)
	}
	defer serveRemote(ctx, dir, devices, host, mux, terms, pushes, logger)()
	srv := &http.Server{
		Handler:           api.RequireLoopback(mux),
		ReadHeaderTimeout: 10 * time.Second,
		// Shutdown does not close sockets; ending their context does.
		BaseContext: func(net.Listener) context.Context { return trust.Local(ctx) },
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	if err := state.WriteHost(dir, state.HostInfo{Addr: ln.Addr().String(), Port: ln.Addr().(*net.TCPAddr).Port, Token: host.Token(), PID: os.Getpid()}); err != nil {
		srv.Close()
		<-done
		return fail(err)
	}
	fmt.Fprintf(stdout, "Flockdeck is at %s\n", desk.PageURL(ln.Addr().String(), host.Token()))
	// Once hooks can reach the host.
	go sessions.StartAgain(ctx)
	// What another host left of git's scratch work in the temporary folder,
	// which may hold thousands of entries: read once the host answers.
	go func() {
		defer guard.Recover("sweeping git's temporary folders")
		sweepGitTemp(time.Hour)
	}()
	go guard.Loop(ctx, "watching for stuck sessions", sessions.WatchStuck)
	// Old uploads go once a window has had time to read its first screen,
	// whose git runs the sweep's would slow, then once a day while the host
	// runs, and stop with the host.
	sweepCtx, stopSweep := context.WithCancel(gitx.Background(ctx))
	swept := make(chan struct{})
	go func() {
		defer guard.Recover("sweeping old uploads")
		defer close(swept)
		daily.Run(sweepCtx, time.Now, sweepUploadsAfter, time.Hour, func(ctx context.Context) bool {
			sessions.SweepUploads(ctx)
			pruneDiscarded(ctx, append(projects.List(), projects.Closed()...), logger)
			// A day is longer than any run, so no running host's folder goes.
			testrun.RemoveStaleCoverDirs(daily.Day)
			return true
		})
	}()
	defer func() {
		stopSweep()
		<-swept
	}()
	select {
	case err = <-done:
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = srv.Shutdown(shutdown)
		<-done
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fail(err)
	}
	if err == nil && restart.Load() {
		next := handover{Addr: ln.Addr().String(), Token: host.Token()}
		again = func() error {
			if err := updater.Apply(); err != nil {
				// The version there was still starts.
				logger.Print("update: ", err)
			}
			if err := writeHandover(dir, next); err != nil {
				return err
			}
			return startAgain(self, append([]string{"serve"}, args...), stdout, stderr)
		}
	}
	return 0, again
}

// pruneDiscarded deletes, in each repository of projects, the refs that
// keep the work of trees discarded more than vcs.DiscardedKeep ago, and
// settles the worktrees a host stopped while making them (vcs.SettlePending).
func pruneDiscarded(ctx context.Context, projects []proto.Project, logger *log.Logger) {
	now := time.Now()
	for _, p := range projects {
		for _, r := range files.ReposUntil(ctx, p.Root) {
			if ctx.Err() != nil {
				return
			}
			dir := filepath.Join(p.Root, filepath.FromSlash(r.Path))
			if err := vcs.PruneDiscarded(ctx, dir, now); err != nil {
				logger.Printf("vcs: pruning the work of discarded trees in %s: %v", dir, err)
			}
			if err := vcs.SettlePending(dir); err != nil {
				logger.Printf("vcs: settling the worktrees a stopped host was making in %s: %v", dir, err)
			}
		}
	}
}

// sweepGitTemp is gitx.SweepTemp, which a test holds back to see that the
// host answers before it runs.
var sweepGitTemp = gitx.SweepTemp

// sweepUploadsAfter is how long after the host starts it first removes old
// uploads and the other leftovers it removes daily.
const sweepUploadsAfter = 30 * time.Second

// quitIfSignalled marks the host as quit when signals, the context of a
// foreground serve that ends on Ctrl+C, SIGTERM, SIGHUP or the end of the
// user's session, has ended. An open window then leaves it stopped, as after
// host.quit. Its sessions start again with the next host either way. An update's restart and
// a failed start end only the host's own context, and are not marked.
func quitIfSignalled(signals context.Context, dir string) {
	if signals.Err() != nil {
		_ = desk.MarkQuit(dir)
	}
}

func machineName() string {
	name, err := os.Hostname()
	if err != nil {
		return "this machine"
	}
	return name
}

// taken reports whether err is a failure to listen on the port addr names,
// rather than on 0 for any free one, or an address refused before trying.
func taken(err error, addr string) bool {
	var op *net.OpError
	_, port, split := net.SplitHostPort(addr)
	return errors.As(err, &op) && op.Op == "listen" && split == nil && port != "0" && port != ""
}

// listenLoopback refuses any address that another machine could reach. The
// host opens no network port; remote access dials out.
func listenLoopback(addr string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("--addr must be a loopback IP address such as 127.0.0.1, not %q", host)
	}
	return net.Listen("tcp", addr)
}

// openHistory opens the local history kept in the state folder, bounded by
// the limits in the settings as they are at each prune.
func openHistory(dir string, prefs *settings.Store, logger *log.Logger, room *diskroom.Watch) (*history.Book, error) {
	store, err := history.OpenDisk(filepath.Join(dir, "history"))
	if err != nil {
		return nil, err
	}
	return history.Open(history.Options{
		Store: store, Source: history.Checkouts{}, Now: time.Now, Log: logger, Disk: room,
		Commits: history.CommitsFile(filepath.Join(dir, "history", "commits.json")),
		Seen:    filepath.Join(dir, "history", "past-age.json"),
		Limits: func() history.Limits {
			s, err := prefs.Get()
			if err != nil {
				s = settings.Defaults()
			}
			return history.Limits{Age: time.Duration(s.History.KeepDays) * 24 * time.Hour, Bytes: int64(s.History.MaxMB) << 20}
		},
	}), nil
}

// backgroundWork is the host's background work as the doctor asks after it.
type backgroundWork struct{}

func (backgroundWork) Stopped() []string { return guard.Stopped() }
