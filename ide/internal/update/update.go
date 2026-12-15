package update

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/internal/guard"
	"github.com/jmwri/flockdeck/internal/selfupdate"
)

// Phases of an update, as proto.UpdateStatus.Phase has them.
const (
	PhaseIdle       = "idle"
	PhaseChecking   = "checking"
	PhaseInstalling = "installing"
	PhaseWaiting    = "waiting"
	PhaseRestarting = "restarting"
)

const maxVersions = 10

// fromFile names the version that staged what is staged.
const fromFile = "staged-from"

// The window ships beside the host and is updated with it.
func init() {
	selfupdate.Companion = "flockdeck-app"
	if runtime.GOOS == "windows" {
		selfupdate.Companion += ".exe"
	}
}

// replyFirst is how long the reply to a restart has to leave.
var replyFirst = 300 * time.Millisecond

// Options configures an Updater.
type Options struct {
	Dir     string // the update directory in the state directory
	Current string // the running build's version
	Exe     string // the program to replace
	// Sessions counts the open sessions and those in the middle of a turn.
	Sessions func() (open, working int)
	// Restart ends the host so that it starts again.
	Restart func()
	// Changed is told after the status changes.
	Changed func()
	Log     *log.Logger

	api  string        // for tests
	tick time.Duration // how often a wait for idle looks again
}

// State is what an Updater knows now.
type State struct {
	Versions                     []string
	CheckedAt                    time.Time
	Phase, Staged, Error, Latest string
	Available                    bool
}

// Updater checks, stages and restarts. One thing happens at a time.
type Updater struct {
	o Options

	mu       sync.Mutex
	releases []*selfupdate.Release
	state    State
	cancel   context.CancelFunc // ends a wait for idle
}

// ErrBusy is the answer while another step is under way.
var ErrBusy = errors.New("an update or restart is already under way")

// New returns an updater.
func New(o Options) *Updater {
	if o.api == "" {
		o.api = githubAPI
	}
	if o.tick == 0 {
		o.tick = 2 * time.Second
	}
	if o.Changed == nil {
		o.Changed = func() {}
	}
	u := &Updater{o: o, state: State{Phase: PhaseIdle}}
	if o.Dir == "" {
		return u
	}
	if staged, stale := Staged(o.Dir, o.Current); stale {
		selfupdate.Discard(o.Dir)
	} else {
		u.state.Staged = staged
	}
	return u
}

// Staged is the version waiting in the update directory dir, staged by the
// version current. stale says one is there that another version staged:
// something else has changed the program since, and applying it could move
// backwards. Staged changes nothing.
func Staged(dir, current string) (version string, stale bool) {
	p, ok := selfupdate.Load(dir)
	if !ok {
		return "", false
	}
	if from, err := os.ReadFile(filepath.Join(dir, fromFile)); err != nil || string(from) != current {
		return "", true
	}
	return p.Version, false
}

// Released reports whether this build is of a release, and so may be updated.
func (u *Updater) Released() bool {
	_, ok := version(u.o.Current)
	return ok
}

// State returns a copy of the state.
func (u *Updater) State() State {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := u.state
	s.Versions = slices.Clone(s.Versions)
	return s
}

func (u *Updater) set(change func(*State)) {
	u.mu.Lock()
	change(&u.state)
	u.mu.Unlock()
	u.o.Changed()
}

// begin moves from idle into a phase.
func (u *Updater) begin(phase string) error {
	u.mu.Lock()
	if u.state.Phase != PhaseIdle {
		u.mu.Unlock()
		return ErrBusy
	}
	u.state.Phase, u.state.Error = phase, ""
	u.mu.Unlock()
	u.o.Changed()
	return nil
}

func (u *Updater) end(err error) error {
	u.set(func(s *State) {
		s.Phase = PhaseIdle
		if err != nil {
			s.Error = err.Error()
		}
	})
	return err
}

// Check reads the latest release and the list of the others, for somebody who
// asked.
func (u *Updater) Check(ctx context.Context) error { return u.checkAs(ctx, true) }

// CheckLatest is the check nobody asked for. It asks only the download site,
// which has no limit on how often, and GitHub if the site fails.
func (u *Updater) CheckLatest(ctx context.Context) error { return u.checkAs(ctx, false) }

func (u *Updater) checkAs(ctx context.Context, all bool) error {
	if err := u.begin(PhaseChecking); err != nil {
		return err
	}
	return u.end(u.check(ctx, all))
}

func (u *Updater) check(ctx context.Context, all bool) error {
	latest, siteErr := siteLatest(ctx)
	if siteErr != nil && u.o.Log != nil {
		u.o.Log.Printf("update: the download site: %v; using GitHub instead", siteErr)
	}
	var list []*selfupdate.Release
	var listErr error
	if all || siteErr != nil {
		list, listErr = releases(ctx, u.o.api)
		if listErr != nil && siteErr != nil {
			return listErr
		}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if siteErr == nil {
		// With no new list, the versions already known are kept.
		if !all || listErr != nil {
			list = slices.Clone(u.releases)
		}
		list = slices.DeleteFunc(list, func(r *selfupdate.Release) bool { return r.Version == latest.Version })
		list = append(list, latest)
		newestFirst(list)
	}
	u.releases = list
	s := &u.state
	s.CheckedAt, s.Versions, s.Latest, s.Available = time.Now(), []string{}, "", false
	for _, r := range list[:min(len(list), maxVersions)] {
		s.Versions = append(s.Versions, r.Version)
	}
	if siteErr == nil {
		s.Latest = latest.Version
	} else if len(list) > 0 {
		s.Latest = list[0].Version
	}
	s.Available = Newer(s.Latest, u.o.Current)
	return nil
}

// Install stages a version, verified, and then restarts. An empty tag is the
// newest. Nothing is changed unless the signature and checksum are right.
func (u *Updater) Install(ctx context.Context, tag string, whenIdle bool) error {
	if !u.Released() {
		return ErrNotReleased
	}
	dir, err := selfupdate.WritesIn(u.o.Exe)
	if err == nil {
		err = writable(dir)
	}
	if err != nil {
		return fmt.Errorf("this copy cannot be replaced; update it the way it was installed: %w", err)
	}
	if err := u.begin(PhaseInstalling); err != nil {
		return err
	}
	if err := u.stage(ctx, tag); err != nil {
		return u.end(err)
	}
	u.restartNow(whenIdle)
	return nil
}

func (u *Updater) stage(ctx context.Context, tag string) error {
	if err := requireKey(); err != nil {
		return err
	}
	if err := u.check(ctx, true); err != nil {
		return err
	}
	u.mu.Lock()
	if tag == "" {
		// The newest is only taken as a move forward: a list with nothing
		// later than this build, its later releases taken down, would
		// otherwise put an older one in. A version named is a choice.
		if !u.state.Available {
			u.mu.Unlock()
			return errors.New("there is no release later than this one")
		}
		tag = u.state.Latest
	}
	rel := find(u.releases, tag)
	u.mu.Unlock()
	if rel == nil {
		return errors.New("there is no release of that version")
	}
	// A version that is listed is downloaded from the site where it has it.
	if r, err := siteRelease(ctx, rel.Version); err == nil {
		rel = r
	}
	p, err := selfupdate.Stage(ctx, rel, u.o.Dir)
	if err != nil {
		return err
	}
	// Refused here, a release that cannot go in is said as it is asked for,
	// not as the host ends.
	if err := selfupdate.Fits(p, u.o.Exe); err != nil {
		selfupdate.Discard(u.o.Dir)
		return err
	}
	if err := os.WriteFile(filepath.Join(u.o.Dir, fromFile), []byte(u.o.Current), 0o600); err != nil {
		selfupdate.Discard(u.o.Dir)
		return err
	}
	u.set(func(s *State) { s.Staged = rel.Version })
	return nil
}

// requireKey refuses when no release key is built in: without one, selfupdate
// would take an unsigned release.
func requireKey() error {
	if len(selfupdate.TrustedKeys()) == 0 {
		return errors.New("this build holds no release key, so it cannot verify a download")
	}
	return nil
}

// find returns the release of a version, or nil.
func find(list []*selfupdate.Release, version string) *selfupdate.Release {
	for _, r := range list {
		if r.Version == version {
			return r
		}
	}
	return nil
}

// writable reports whether the program can be replaced: one a package put in
// /usr/bin is the package manager's to update.
func writable(dir string) error {
	f, err := os.CreateTemp(dir, ".flockdeck-update-*")
	if err != nil {
		return err
	}
	f.Close()
	return os.Remove(f.Name())
}

// Restart restarts the host, now or once no session is working.
func (u *Updater) Restart(whenIdle bool) error {
	if err := u.begin(PhaseRestarting); err != nil {
		return err
	}
	u.restartNow(whenIdle)
	return nil
}

// restartNow is called with the phase already taken. The reply to the request
// that asked goes out first.
func (u *Updater) restartNow(whenIdle bool) {
	ctx, cancel := context.WithCancel(context.Background())
	u.mu.Lock()
	u.cancel = cancel
	if whenIdle {
		u.state.Phase = PhaseWaiting
	} else {
		u.state.Phase = PhaseRestarting
	}
	u.mu.Unlock()
	u.o.Changed()
	go func() {
		defer guard.Recover("installing an update when idle")
		defer cancel()
		t := time.NewTicker(u.o.tick)
		defer t.Stop()
		for whenIdle {
			if _, working := u.o.Sessions(); working == 0 {
				break
			}
			select {
			case <-ctx.Done():
				_ = u.end(nil)
				return
			case <-t.C:
			}
		}
		u.set(func(s *State) { s.Phase = PhaseRestarting })
		select {
		case <-ctx.Done():
			_ = u.end(nil)
		case <-time.After(replyFirst):
			u.o.Restart()
		}
	}()
}

// Cancel stops waiting for the sessions. A staged version stays staged.
func (u *Updater) Cancel() {
	u.mu.Lock()
	cancel := u.cancel
	u.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Apply puts a staged version in place of the program. It is called as the
// host ends, after everything else has stopped.
func (u *Updater) Apply() error {
	if _, ok := selfupdate.Load(u.o.Dir); !ok {
		return nil
	}
	return selfupdate.Apply(u.o.Dir, u.o.Exe)
}
