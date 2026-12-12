// Package runs keeps each project's run configurations: named commands that
// run in a new terminal in a checkout. They are kept on the host, in
// runs.json, and never read from a repository, so opening a project runs
// nothing it brought.
package runs

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Store keeps every project's run configurations, by project id.
type Store interface {
	// Load reads them. A damaged store is set aside and read as empty, and
	// aside says where it went.
	Load() (all map[string][]proto.RunConfig, aside string, err error)
	Save(map[string][]proto.RunConfig) error
}

// File is a Store in one JSON file.
type File string

func (f File) Load() (map[string][]proto.RunConfig, string, error) {
	all := map[string][]proto.RunConfig{}
	_, aside, err := statefile.Recover(string(f), &all)
	if all == nil {
		all = map[string][]proto.RunConfig{}
	}
	return all, aside, err
}

func (f File) Save(all map[string][]proto.RunConfig) error { return statefile.Save(string(f), all) }

// Book holds the run configurations.
type Book struct {
	store Store

	mu  sync.Mutex
	all map[string][]proto.RunConfig
	// unreadable is where a damaged store was moved to, until the person has
	// been told.
	unreadable string
}

// Open reads the run configurations store keeps.
func Open(store Store) (*Book, error) {
	all, aside, err := store.Load()
	if err != nil {
		return nil, err
	}
	return &Book{store: store, all: all, unreadable: aside}, nil
}

// Unreadable is where the configurations that could not be read were moved,
// or "" once the person has been told or when there were none.
func (b *Book) Unreadable() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.unreadable
}

// Told forgets Unreadable: the person has seen it.
func (b *Book) Told() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.unreadable = ""
}

// Forget removes the configurations of projects that are gone: those known
// says no to.
func (b *Book) Forget(known func(project string) bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	all := maps.Clone(b.all)
	maps.DeleteFunc(all, func(project string, _ []proto.RunConfig) bool { return !known(project) })
	if len(all) == len(b.all) {
		return nil
	}
	if err := b.store.Save(all); err != nil {
		return err
	}
	b.all = all
	return nil
}

// List is a project's run configurations, in the order they were made.
func (b *Book) List(project string) []proto.RunConfig {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]proto.RunConfig{}, b.all[project]...)
}

// Get is a project's run configuration by id.
func (b *Book) Get(project, runID string) (proto.RunConfig, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if i := b.index(project, runID); i >= 0 {
		return b.all[project][i], nil
	}
	return proto.RunConfig{}, api.Errorf(proto.CodeNotFound, "that run configuration is gone")
}

// index is where runID is in the project's list, or -1. The caller holds b.mu.
func (b *Book) index(project, runID string) int {
	return slices.IndexFunc(b.all[project], func(r proto.RunConfig) bool { return r.ID == runID })
}

// Save adds r to the project, or replaces the configuration with its ID, and
// returns it as kept.
func (b *Book) Save(project string, r proto.RunConfig) (proto.RunConfig, error) {
	r.Name, r.Command, r.Folder = strings.TrimSpace(r.Name), strings.TrimSpace(r.Command), strings.Trim(r.Folder, "/ ")
	r.EnvFile = strings.Trim(r.EnvFile, "/ ")
	if err := check(r); err != nil {
		return r, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	list := slices.Clone(b.all[project])
	switch i := b.index(project, r.ID); {
	case r.ID == "":
		if len(list) >= proto.MaxRuns {
			return r, api.Errorf(proto.CodeTooLarge, "a project keeps at most %d run configurations", proto.MaxRuns)
		}
		r.ID = id.New(8)
		list = append(list, r)
	case i < 0:
		return r, api.Errorf(proto.CodeNotFound, "that run configuration is gone")
	default:
		list[i] = r
	}
	return r, b.keep(project, list)
}

// Delete removes a project's run configuration. One already gone is no error.
func (b *Book) Delete(project, runID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := b.index(project, runID)
	if i < 0 {
		return nil
	}
	return b.keep(project, slices.Delete(slices.Clone(b.all[project]), i, i+1))
}

// keep stores list as the project's, and holds it only if that worked. The
// caller holds b.mu.
func (b *Book) keep(project string, list []proto.RunConfig) error {
	all := maps.Clone(b.all)
	if all == nil {
		all = map[string][]proto.RunConfig{}
	}
	if len(list) == 0 {
		delete(all, project)
	} else {
		all[project] = list
	}
	if err := b.store.Save(all); err != nil {
		return err
	}
	b.all = all
	return nil
}

// check refuses a configuration that cannot be typed as one line, or whose
// folder is not a path inside a checkout.
func check(r proto.RunConfig) error {
	switch {
	case r.Name == "":
		return api.Errorf(proto.CodeInvalid, "a run configuration needs a name")
	case r.Command == "":
		return api.Errorf(proto.CodeInvalid, "a run configuration needs a command")
	case len(r.Name) > proto.MaxRunName:
		return api.Errorf(proto.CodeTooLarge, "a name is at most %d bytes", proto.MaxRunName)
	case len(r.Command) > proto.MaxRunCommand:
		return api.Errorf(proto.CodeTooLarge, "a command is at most %d bytes", proto.MaxRunCommand)
	case !plain(r.Name) || !plain(r.Command):
		// A line break or an escape typed into a shell would run more than
		// the one command, or press keys.
		return api.Errorf(proto.CodeInvalid, "a name or command is one line of plain text, without control characters")
	}
	if _, err := files.Clean(r.Folder); err != nil {
		return err
	}
	return checkEnv(r)
}

func plain(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}
