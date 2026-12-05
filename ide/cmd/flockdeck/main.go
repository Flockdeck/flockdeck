// Command flockdeck is the IDE's host.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/checks"
	"github.com/jmwri/flockdeck/ide/internal/claude"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/keys"
	"github.com/jmwri/flockdeck/ide/internal/lsp"
	"github.com/jmwri/flockdeck/ide/internal/push"
	"github.com/jmwri/flockdeck/ide/internal/spawn"
	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/internal/term"
	"github.com/jmwri/flockdeck/ide/internal/trust"
	meter "github.com/jmwri/flockdeck/ide/internal/usage"
	"github.com/jmwri/flockdeck/ide/internal/vcs"
	"github.com/jmwri/flockdeck/ide/internal/webui"
	"github.com/jmwri/flockdeck/ide/proto"
)

// version is set by the linker.
var version = "dev"

const usage = `usage: flockdeck <command>

  serve [--addr 127.0.0.1:0]   serve the IDE on this computer
  hook                         receive a Claude Code hook event
  mcp                          serve a session the tools to start helpers
  remote <enable|disable|status|pair|verify|role|revoke|list|notices>
  version
`

// stopSignals end the host in order, so that its terminals are closed. SIGHUP
// is what a closed console or a dropped ssh connection sends.
var stopSignals = []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "serve":
		return serve(ctx, args[1:], stdout, stderr)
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
	case "version":
		fmt.Fprintln(stdout, version)
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "flockdeck: unknown command %q\n%s", args[0], usage)
	return 2
}

func serve(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "127.0.0.1:0", "loopback address and port to listen on")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dir, err := state.Dir()
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	// Held before anything is read from the state directory, and let go after
	// everything else has stopped.
	release, err := state.LockHost(dir)
	if errors.Is(err, state.ErrHostRunning) {
		fmt.Fprintln(stderr, "flockdeck:", err)
		if info, err := state.ReadHost(dir); err == nil {
			// Without the token: this output may be a log others can read.
			fmt.Fprintf(stderr, "flockdeck: it is listening at http://%s/. Use the address it printed when it started.\n", info.Addr)
		}
		return 1
	}
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	defer release()
	ln, err := listenLoopback(*addr)
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	defer ln.Close()
	machine, err := os.Hostname()
	if err != nil {
		machine = "this computer"
	}
	logger := log.New(stderr, "flockdeck: ", log.LstdFlags)
	devices := trust.Open(trust.Options{Dir: dir, Machine: machine, Log: logger})
	defer devices.Close()
	host := api.New(api.Options{Version: version, Machine: machine, Log: logger, OnForbidden: devices.Forbidden})
	files.Protect(dir)
	projects, err := files.OpenProjects(dir)
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	go files.Register(host, projects).Run(ctx)
	terms := term.NewManager()
	defer terms.CloseAll()
	term.Register(host, terms, projects.Checkout)
	vcs.Register(host, projects.Checkout)
	servers := lsp.New(lsp.Options{Resolve: projects.Checkout, Broadcast: host.Broadcast, Log: logger})
	defer servers.Close()
	lsp.Register(host, servers)
	runner, err := checks.Open(dir, host.Broadcast, logger)
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	defer runner.Close()
	checks.Register(host, runner, projects.Checkout, devices.Record)
	checks.RegisterMerge(host, runner, projects.Checkout, devices.Record)
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	pushes := push.New(devices, logger)
	push.Register(host, pushes)
	book, err := meter.Open(dir, host.Broadcast)
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	meter.Register(host, book)
	apiKeys, err := keys.Open(dir)
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	keys.Register(host, apiKeys, func(id string) error { _, err := projects.Get(id); return err }, devices.Record)
	roles, err := spawn.OpenRoles(dir)
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	team, err := spawn.Open(spawn.Options{StateDir: dir, Roles: roles, Project: projects.Get, Broadcast: host.Broadcast, Log: logger})
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	sessions, err := claude.New(claude.Options{
		Team:     team,
		Keys:     apiKeys.Env,
		StateDir: dir, Projects: projects, Terminals: claude.Hosted(terms),
		Self: self, Endpoint: "http://" + ln.Addr().String() + claude.HookPath,
		Log: logger, Status: book,
		Broadcast: func(event string, data any) { host.Broadcast(event, data); pushes.Observe(event, data) },
	})
	if err != nil {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	claude.Register(host, sessions)
	team.Bind(sessions)
	spawn.Register(host, team, devices.Record)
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
	vcs.RegisterWorktrees(host, projects.Checkout, sessions.RunningIn)
	mux := http.NewServeMux()
	mux.Handle(claude.HookPath, sessions)
	mux.Handle(spawn.Path, team.Handler(sessions.Token()))
	mux.HandleFunc(claude.StatusLinePath, sessions.StatusLine)
	mux.Handle(proto.WSPath, host)
	mux.Handle("/", webui.Handler())
	defer serveRemote(ctx, dir, devices, host, mux, terms, pushes, logger)()
	srv := &http.Server{
		Handler:           api.RequireLoopback(mux),
		ReadHeaderTimeout: 10 * time.Second,
		// Shutdown does not close sockets; ending their context does.
		BaseContext: func(net.Listener) context.Context { return trust.Local(ctx) },
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	if err := state.WriteHost(dir, state.HostInfo{Addr: ln.Addr().String(), Port: ln.Addr().(*net.TCPAddr).Port, Token: host.Token()}); err != nil {
		srv.Close()
		<-done
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	fmt.Fprintf(stdout, "Flockdeck is at %s\n", pageURL(ln.Addr().String(), host.Token()))
	select {
	case err = <-done:
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = srv.Shutdown(shutdown)
		<-done
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	return 0
}

// pageURL is the address to open. The token goes in the fragment, which the
// browser never sends in a request.
func pageURL(addr, token string) string {
	return fmt.Sprintf("http://%s/#%s=%s", addr, proto.TokenFragment, token)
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
