package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/autostart"
	"github.com/jmwri/flockdeck/ide/internal/claude"
	"github.com/jmwri/flockdeck/ide/internal/desk"
	"github.com/jmwri/flockdeck/ide/internal/doctor"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/keys"
	"github.com/jmwri/flockdeck/ide/internal/lsp"
	"github.com/jmwri/flockdeck/ide/internal/settings"
	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/internal/tunnel"
	"github.com/jmwri/flockdeck/ide/internal/update"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

const doctorUsage = `usage: flockdeck doctor [--json]

Checks this machine: Claude Code, git, Flockdeck, the data folder, disk
space, start at sign-in, the relay, updates and each open project. Each
problem comes with what to do. It exits 1 when a check fails.
`

// doctorCommand is flockdeck doctor: it checks this computer and prints a
// line for each thing it looked at. It exits 1 when any line is a fail.
func doctorCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flags("doctor", doctorUsage, stderr)
	asJSON := fs.Bool("json", false, "print the report as JSON, to send to support")
	if help(args, stdout, fs, doctorUsage) {
		return exitOK
	}
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() > 0 {
		return usageError(stderr, "doctor", fmt.Sprintf("doctor takes no argument %q", fs.Arg(0)))
	}
	dir, err := state.Dir()
	if err != nil {
		sayError(stderr, err)
		return 1
	}
	self, err := os.Executable()
	if err != nil {
		sayError(stderr, err)
		return 1
	}
	report := doctor.Examine(ctx, version, commandSources(dir, self))
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
	} else {
		doctor.Print(stdout, report.Checks)
	}
	if doctor.Failed(report.Checks) {
		return 1
	}
	return 0
}

// commandSources are what flockdeck doctor reads: this computer as it is,
// and the host only through host.json and its proof.
func commandSources(dir, self string) doctor.Sources {
	starts, err := openAutostart(dir, self)
	s := sharedSources(dir, starts, err)
	s.Claude = claudeOnPath(claude.Inspect)
	s.Host = probedHost(dir)
	s.Updater = savedUpdates(dir)
	ws := workspace{list: func() ([]proto.Project, error) {
		c, err := files.ReadConfig(dir)
		if err != nil {
			return nil, err
		}
		return c.Projects()
	}}
	// Unreadable, no project's key is said.
	if saved, err := keys.Open(dir); err == nil {
		ws.keys = saved.Env
	}
	s.Workspace = ws
	return s
}

// sharedSources are the sources the command and the host read alike.
// starts is the login item as openAutostart opened it, or err.
func sharedSources(dir string, starts *autostart.Autostart, err error) doctor.Sources {
	s := doctor.Sources{
		Git:    gitVersion(gitx.Version),
		Folder: state.Folder{Dir: dir},
		Relay:  savedRelay(dir),
	}
	// Without a home folder, paths are shown whole.
	s.Home, _ = os.UserHomeDir()
	if err != nil {
		s.LoginItem = unreadable{err}
	} else {
		s.LoginItem = starts
	}
	return s
}

type claudeOnPath func(context.Context) proto.ClaudeStatus

func (f claudeOnPath) Claude(ctx context.Context) proto.ClaudeStatus { return f(ctx) }

type gitVersion func(context.Context) (string, error)

func (f gitVersion) GitVersion(ctx context.Context) (string, error) { return f(ctx) }

// unreadable is a login item that could not be opened.
type unreadable struct{ err error }

func (u unreadable) On() (bool, error) { return false, u.err }

// probedHost asks the address in host.json for the host's proof.
type probedHost string

func (dir probedHost) Host(context.Context) doctor.HostState {
	info, err := state.ReadHost(string(dir))
	if err != nil {
		return doctor.HostState{}
	}
	_, found := desk.Probe(string(dir))
	return doctor.HostState{Running: found == desk.ThisHost, Other: found == desk.Unproven, Port: info.Port}
}

// runningHost is the host asking about itself.
type runningHost int

func (port runningHost) Host(context.Context) doctor.HostState {
	return doctor.HostState{Running: true, Port: int(port)}
}

// savedRelay reads remote.json and pings the relay it names.
type savedRelay string

func (dir savedRelay) Remote() (doctor.RemoteSettings, error) {
	on, relay, err := tunnel.Saved(string(dir))
	return doctor.RemoteSettings{Enabled: on, Relay: relay}, err
}

func (savedRelay) Ping(ctx context.Context, relay string) (doctor.Ping, error) {
	took, skew, err := tunnel.Ping(ctx, relay, time.Now)
	return doctor.Ping{Took: took, Skew: skew}, err
}

// savedUpdates is the update state on disk. Without asking for releases, which
// the command does not, it knows of no newer one than a staged update.
type savedUpdates string

func (dir savedUpdates) Updates() doctor.UpdateState {
	staged, _ := update.Staged(filepath.Join(string(dir), "update"), version)
	return doctor.UpdateState{
		Version:  version,
		Released: update.New(update.Options{Current: version}).Released(),
		Daily:    dailyCheck(func() (proto.Settings, error) { return savedSettings(string(dir)) }),
		Staged:   staged,
	}
}

func savedSettings(dir string) (proto.Settings, error) {
	c, err := files.ReadConfig(dir)
	if err != nil {
		return settings.Defaults(), err
	}
	return settings.Read(c)
}

// dailyCheck is the update check setting, which is on unless it reads off.
func dailyCheck(get func() (proto.Settings, error)) bool {
	s, err := get()
	return err != nil || s.UpdateCheck
}

// hostUpdates is the running updater's state.
type hostUpdates struct {
	updater  *update.Updater
	settings func() (proto.Settings, error)
}

func (h hostUpdates) Updates() doctor.UpdateState {
	st := h.updater.State()
	u := doctor.UpdateState{Version: version, Released: h.updater.Released(), Daily: dailyCheck(h.settings), Staged: st.Staged}
	if st.Available {
		u.Latest = st.Latest
	}
	return u
}

// workspace looks at the projects' folders on this computer.
type workspace struct {
	list func() ([]proto.Project, error)
	// keys are the variables saved for a project; nil for none.
	keys func(projectID string) []string
}

func (w workspace) Projects() ([]proto.Project, error) { return w.list() }

func (w workspace) KeySaved(projectID string) bool {
	return w.keys != nil && claude.SignsIn(w.keys(projectID))
}

func (workspace) Folder(ctx context.Context, root string) doctor.ProjectFolder {
	fi, err := os.Stat(root)
	if err != nil {
		return doctor.ProjectFolder{}
	}
	if !fi.IsDir() {
		return doctor.ProjectFolder{Exists: true, NotDir: true}
	}
	f := doctor.ProjectFolder{Exists: true}
	for _, r := range files.ReposUntil(ctx, root) {
		f.Repos = append(f.Repos, r.Path)
	}
	return f
}

func (workspace) Servers(root string, repos []string) []doctor.LanguageServer {
	var servers []doctor.LanguageServer
	for _, n := range lsp.Needs(root, repos) {
		servers = append(servers, doctor.LanguageServer{Language: n.Language, Program: n.Program, Missing: n.Missing})
	}
	return servers
}
