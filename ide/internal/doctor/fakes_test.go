package doctor

import (
	"context"
	"errors"

	"github.com/jmwri/flockdeck/ide/proto"
)

var errFake = errors.New("fake failure")

type fakeClaude proto.ClaudeStatus

func (f fakeClaude) Claude(context.Context) proto.ClaudeStatus { return proto.ClaudeStatus(f) }

type fakeGit struct {
	version string
	err     error
}

func (f fakeGit) GitVersion(context.Context) (string, error) { return f.version, f.err }

type fakeHost HostState

func (f fakeHost) Host(context.Context) HostState { return HostState(f) }

type fakeFolder struct {
	path                  string
	writable, permissions error
	private               bool
	free                  uint64
	freeErr               error
	aside                 []string
}

func (f fakeFolder) Path() string                { return f.path }
func (f fakeFolder) Writable() error             { return f.writable }
func (f fakeFolder) Private() (bool, error)      { return f.private, f.permissions }
func (f fakeFolder) Free() (uint64, error)       { return f.free, f.freeErr }
func (f fakeFolder) SetAside() ([]string, error) { return f.aside, nil }

type fakeLoginItem struct {
	on  bool
	err error
}

func (f fakeLoginItem) On() (bool, error) { return f.on, f.err }

type fakeRelay struct {
	set     RemoteSettings
	setErr  error
	ping    Ping
	pingErr error
	pinged  *string
}

func (f fakeRelay) Remote() (RemoteSettings, error) { return f.set, f.setErr }

func (f fakeRelay) Ping(_ context.Context, relay string) (Ping, error) {
	if f.pinged != nil {
		*f.pinged = relay
	}
	return f.ping, f.pingErr
}

type fakeUpdater UpdateState

func (f fakeUpdater) Updates() UpdateState { return UpdateState(f) }

type fakeWorkspace struct {
	projects []proto.Project
	err      error
	folders  map[string]ProjectFolder
	servers  map[string][]LanguageServer
	asked    map[string][]string // the repos Servers was given, by root
	keyed    map[string]bool     // the projects with a key saved, by ID
}

func (f fakeWorkspace) KeySaved(projectID string) bool { return f.keyed[projectID] }

func (f fakeWorkspace) Projects() ([]proto.Project, error) { return f.projects, f.err }
func (f fakeWorkspace) Folder(_ context.Context, root string) ProjectFolder {
	return f.folders[root]
}

func (f fakeWorkspace) Servers(root string, repos []string) []LanguageServer {
	if f.asked != nil {
		f.asked[root] = repos
	}
	return f.servers[root]
}

// healthy are sources on a computer where every check is ok.
func healthy() Sources {
	return Sources{
		Claude:    fakeClaude{Installed: true, Version: "2.1.300"},
		Git:       fakeGit{version: "2.47.1"},
		Host:      fakeHost{Running: true, Port: 1},
		Folder:    fakeFolder{path: "/data", private: true, free: 50 << 30},
		LoginItem: fakeLoginItem{},
		Relay:     fakeRelay{},
		Updater:   fakeUpdater{Version: "v1.0.13", Released: true, Daily: true},
		Workspace: fakeWorkspace{},
	}
}
