package doctor

import (
	"context"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/claude"
	"github.com/jmwri/flockdeck/ide/proto"
)

// ClaudeCode says which Claude Code is installed and whether it is signed in.
type ClaudeCode interface {
	Claude(ctx context.Context) proto.ClaudeStatus
}

// SavedKeys says which projects have a key Claude Code signs in with saved
// in Flockdeck.
type SavedKeys interface {
	Projects() ([]proto.Project, error)
	KeySaved(projectID string) bool
}

// Claude checks the Claude Code version against the oldest Flockdeck runs,
// and the sign-in when Claude Code says. Any key Claude Code signs in with
// counts as signed in, and a key saved for some projects lets sessions start
// in those. Keys may be nil.
type Claude struct {
	Code ClaudeCode
	Keys SavedKeys
}

func (Claude) Name() string { return "Claude Code" }

func (c Claude) Run(ctx context.Context) []proto.DoctorCheck {
	name := c.Name()
	st := c.Code.Claude(ctx)
	switch {
	case !st.Installed:
		return []proto.DoctorCheck{fail(name, "not found", claude.NotFoundFix)}
	case st.Version == "":
		return []proto.DoctorCheck{fail(name, "its version could not be read", "Run claude --version in a terminal to see what is wrong, then reinstall Claude Code if it does not answer.")}
	case !claude.Supports(st.Version):
		return []proto.DoctorCheck{fail(name, fmt.Sprintf("%s is older than %s", st.Version, claude.MinVersion), "Run claude update, then check again.")}
	}
	lines := []proto.DoctorCheck{ok(name, st.Version)}
	switch {
	case st.SignedIn != nil && *st.SignedIn:
		lines = append(lines, ok("Claude sign-in", "signed in"))
	case st.APIKey:
		lines = append(lines, ok("Claude sign-in", "an API key is set"))
	case st.SignedIn != nil:
		if keyed := c.keyedProjects(); len(keyed) > 0 {
			lines = append(lines, warn("Claude sign-in", "signed out; sessions start only in "+andList(keyed)+", which have an API key saved",
				"Run claude auth login in a terminal and sign in to start sessions in every project."))
		} else {
			lines = append(lines, fail("Claude sign-in", "signed out", "Run claude auth login in a terminal and sign in."))
		}
	}
	return lines
}

// keyedProjects names the projects with a key saved for them.
func (c Claude) keyedProjects() []string {
	if c.Keys == nil {
		return nil
	}
	list, err := c.Keys.Projects()
	if err != nil {
		return nil
	}
	var names []string
	for _, p := range list {
		if c.Keys.KeySaved(p.ID) {
			names = append(names, p.Name)
		}
	}
	return names
}

// andList is names as a sentence lists them: "a", "a and b", "a, b and c".
func andList(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// GitProgram gives the installed git's version, as git --version prints it
// after "git version".
type GitProgram interface {
	GitVersion(ctx context.Context) (string, error)
}

// Git checks that git is installed.
type Git struct{ Program GitProgram }

func (Git) Name() string { return "git" }

func (g Git) Run(ctx context.Context) []proto.DoctorCheck {
	v, err := g.Program.GitVersion(ctx)
	if err != nil {
		return []proto.DoctorCheck{fail(g.Name(), reason(err), "Install git and make sure it is on PATH, then restart Flockdeck.")}
	}
	return []proto.DoctorCheck{ok(g.Name(), v)}
}

// HostState is what answers at the address in host.json.
type HostState struct {
	Running bool // the host answered and proved it is this one
	Other   bool // something answered and did not prove it
	Port    int
}

// HostFinder looks for the running host.
type HostFinder interface {
	Host(ctx context.Context) HostState
}

// Host checks that the host is running, and on which port.
type Host struct{ Finder HostFinder }

func (Host) Name() string { return "Host" }

func (h Host) Run(ctx context.Context) []proto.DoctorCheck {
	name := h.Name()
	st := h.Finder.Host(ctx)
	switch {
	case st.Running:
		return []proto.DoctorCheck{ok(name, fmt.Sprintf("running on port %d", st.Port))}
	case st.Other:
		return []proto.DoctorCheck{fail(name, fmt.Sprintf("another program is answering on port %d", st.Port), "Close the program using that port, then start Flockdeck.")}
	}
	return []proto.DoctorCheck{warn(name, "not running", "Run flockdeck start, or open Flockdeck.")}
}

// Folder is the host's data folder.
type Folder interface {
	Path() string
	// Writable makes and removes a file there.
	Writable() error
	// Private reports whether only this user may open the folder. Windows
	// says true: the folder is in the user's own profile.
	Private() (bool, error)
	// Free is the space left on its drive, in bytes.
	Free() (uint64, error)
	// SetAside is the state files that could not be read and were moved aside
	// as the host started.
	SetAside() ([]string, error)
}

// DataFolder checks that the host can write its data folder and that others
// cannot read it, and names the state files the host moved aside because it
// could not read them.
type DataFolder struct{ Folder Folder }

func (DataFolder) Name() string { return "Data folder" }

func (d DataFolder) Run(context.Context) []proto.DoctorCheck {
	checks := d.access()
	aside, err := d.Folder.SetAside()
	switch {
	case err != nil:
	case len(aside) == 1:
		checks = append(checks, warn(d.Name(), "a file could not be read and was moved aside: "+aside[0],
			"Flockdeck started without it. Open it if you need what it held, then delete it."))
	case len(aside) > 1:
		checks = append(checks, warn(d.Name(), fmt.Sprintf("%d files could not be read and were moved aside: %s", len(aside), strings.Join(aside, ", ")),
			"Flockdeck started without them. Open them if you need what they held, then delete them."))
	}
	return checks
}

func (d DataFolder) access() []proto.DoctorCheck {
	name := d.Name()
	path := d.Folder.Path()
	if err := d.Folder.Writable(); err != nil {
		return []proto.DoctorCheck{fail(name, fmt.Sprintf("%s cannot be written: %s", path, reason(err)), "Give your user account full control of that folder, then restart Flockdeck.")}
	}
	private, err := d.Folder.Private()
	if err != nil {
		return []proto.DoctorCheck{warn(name, fmt.Sprintf("the permissions of %s could not be read: %s", path, reason(err)), "Check that your user account owns that folder.")}
	}
	if !private {
		fix := "Run chmod 700 on that folder."
		if runtime.GOOS == "windows" {
			fix = "Restart Flockdeck, which lets only you open it. If this stays, remove other accounts on that folder's Security tab."
		}
		return []proto.DoctorCheck{warn(name, fmt.Sprintf("other users can open %s", path), fix)}
	}
	return []proto.DoctorCheck{ok(name, path)}
}

// Space below these is a warn and a fail.
const (
	lowSpace  = 5 << 30
	fullSpace = 1 << 30
)

// DiskSpace checks the space left on the data folder's drive.
type DiskSpace struct{ Folder Folder }

func (DiskSpace) Name() string { return "Disk space" }

func (d DiskSpace) Run(context.Context) []proto.DoctorCheck {
	name := d.Name()
	free, err := d.Folder.Free()
	if err != nil {
		return []proto.DoctorCheck{warn(name, "could not be read: "+reason(err), "Check the drive that holds "+d.Folder.Path()+".")}
	}
	detail := gigabytes(free) + " free"
	fix := "Free some space on the drive that holds " + d.Folder.Path() + "."
	switch {
	case free < fullSpace:
		return []proto.DoctorCheck{fail(name, detail, fix)}
	case free < lowSpace:
		return []proto.DoctorCheck{warn(name, detail, fix)}
	}
	return []proto.DoctorCheck{ok(name, detail)}
}

func gigabytes(n uint64) string {
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

// LoginItem is the start at sign-in setting.
type LoginItem interface {
	On() (bool, error)
}

// StartAtSignIn says whether the host starts when the user signs in.
type StartAtSignIn struct{ Item LoginItem }

func (StartAtSignIn) Name() string { return "Start at sign-in" }

func (s StartAtSignIn) Run(context.Context) []proto.DoctorCheck {
	name := s.Name()
	on, err := s.Item.On()
	switch {
	case err != nil:
		return []proto.DoctorCheck{warn(name, "could not be read: "+reason(err), "Run flockdeck autostart on to set it again.")}
	case on:
		return []proto.DoctorCheck{ok(name, "on")}
	}
	return []proto.DoctorCheck{ok(name, "off")}
}

// RemoteSettings is the saved remote access setting.
type RemoteSettings struct {
	Enabled bool
	Relay   string
}

// Ping is one request to the relay: how long the answer took, and how far
// the relay's clock is ahead of this one.
type Ping struct {
	Took, Skew time.Duration
}

// RelayLink reads the remote access setting and asks the relay.
type RelayLink interface {
	Remote() (RemoteSettings, error)
	Ping(ctx context.Context, relay string) (Ping, error)
}

// Answers slower than slowRelay are a warn. A clock further off than
// clockWarn is a warn, and than clockFail a fail.
const (
	slowRelay = 2 * time.Second
	clockWarn = time.Minute
	clockFail = 5 * time.Minute
)

// Relay checks that the relay answers, how fast, and the clock against it.
// The relay is the only computer the doctor asks over the network, and only
// when remote access is on.
type Relay struct{ Link RelayLink }

func (Relay) Name() string { return "Relay" }

func (r Relay) Run(ctx context.Context) []proto.DoctorCheck {
	name := r.Name()
	set, err := r.Link.Remote()
	if err != nil {
		return []proto.DoctorCheck{warn(name, "the remote access setting could not be read: "+reason(err), "Run flockdeck remote disable, then flockdeck remote enable.")}
	}
	if !set.Enabled {
		return []proto.DoctorCheck{ok(name, "remote access is off")}
	}
	host := set.Relay
	if u, err := url.Parse(set.Relay); err == nil && u.Host != "" {
		host = u.Host
	}
	p, err := r.Link.Ping(ctx, set.Relay)
	if err != nil {
		return []proto.DoctorCheck{fail(name, fmt.Sprintf("%s did not answer: %s", host, reason(err)), "Check this machine's internet connection and any firewall or proxy, then run flockdeck doctor again.")}
	}
	took := fmt.Sprintf("%s answered in %d ms", host, p.Took.Milliseconds())
	lines := []proto.DoctorCheck{ok(name, took)}
	if p.Took > slowRelay {
		lines[0] = warn(name, took, "Remote devices will be slow from here. Check this machine's connection.")
	}
	return append(lines, clock(p.Skew))
}

func clock(skew time.Duration) proto.DoctorCheck {
	const name = "Clock"
	off := skew.Abs().Round(time.Second)
	way := "ahead of"
	if skew > 0 {
		way = "behind"
	}
	detail := fmt.Sprintf("%s %s the relay", off, way)
	fix := "Turn on setting the time automatically in this machine's date and time settings."
	switch {
	case off > clockFail:
		return fail(name, detail, fix)
	case off > clockWarn:
		return warn(name, detail, fix)
	}
	return ok(name, fmt.Sprintf("within %s of the relay", max(off, time.Second)))
}

// UpdateState is what the updater knows. Latest is set only after a check
// for a release has found one newer than Version.
type UpdateState struct {
	Version  string
	Released bool // a release build, which can be updated
	Daily    bool // a release is looked for once a day
	Staged   string
	Latest   string
}

// Updater gives the update state.
type Updater interface {
	Updates() UpdateState
}

// Updates says what the host updates from and whether an update waits.
type Updates struct{ Updater Updater }

func (Updates) Name() string { return "Updates" }

func (u Updates) Run(context.Context) []proto.DoctorCheck {
	name := u.Name()
	st := u.Updater.Updates()
	switch {
	case !st.Released:
		return []proto.DoctorCheck{ok(name, st.Version+", a build that is not a release and does not update")}
	case st.Staged != "":
		return []proto.DoctorCheck{warn(name, fmt.Sprintf("Flockdeck %s is downloaded and waiting", st.Staged), "Restart Flockdeck from Settings > Updates to install it.")}
	case st.Latest != "":
		return []proto.DoctorCheck{warn(name, fmt.Sprintf("Flockdeck %s is out; this is %s", st.Latest, st.Version), "Install it from Settings > Updates, or run flockdeck update.")}
	case !st.Daily:
		return []proto.DoctorCheck{ok(name, st.Version+", stable releases, daily check off")}
	}
	return []proto.DoctorCheck{ok(name, st.Version+", stable releases, checked daily")}
}

// BackgroundWork names the host's background work that stopped for good:
// a watcher or a poller that failed again each time it was restarted.
type BackgroundWork interface {
	Stopped() []string
}

// Background says whether all of the host's background work still runs. Run
// where there is none to ask, as outside the host, it says nothing.
type Background struct{ Work BackgroundWork }

func (Background) Name() string { return "Background work" }

func (b Background) Run(context.Context) []proto.DoctorCheck {
	if b.Work == nil {
		return nil
	}
	stopped := b.Work.Stopped()
	if len(stopped) == 0 {
		return []proto.DoctorCheck{ok(b.Name(), "all running")}
	}
	return []proto.DoctorCheck{fail(b.Name(), "stopped after failing again and again: "+strings.Join(stopped, ", "),
		"Restart Flockdeck to start it again, and send the Flockdeck log to support.")}
}
