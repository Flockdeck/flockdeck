package debug

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Lines is a project's breakpoints: by path relative to the checkout, the
// lines counted from 1, in order.
type Lines map[string][]int

// BreakpointStore keeps every project's breakpoints, by project id.
type BreakpointStore interface {
	Load() (map[string]Lines, error)
	Save(map[string]Lines) error
}

// BreakpointFile is a BreakpointStore in one JSON file. A damaged one is set
// aside and read as empty: breakpoints are easily set again.
type BreakpointFile string

func (f BreakpointFile) Load() (map[string]Lines, error) {
	all := map[string]Lines{}
	_, _, err := statefile.Recover(string(f), &all)
	if all == nil {
		all = map[string]Lines{}
	}
	return all, err
}

func (f BreakpointFile) Save(all map[string]Lines) error { return statefile.Save(string(f), all) }

// Breakpoints holds the breakpoints of every project.
type Breakpoints struct {
	store BreakpointStore
	mu    sync.Mutex
	all   map[string]Lines
}

// OpenBreakpoints reads what store keeps.
func OpenBreakpoints(store BreakpointStore) (*Breakpoints, error) {
	all, err := store.Load()
	if err != nil {
		return nil, err
	}
	return &Breakpoints{store: store, all: all}, nil
}

// Of is a copy of a project's breakpoints.
func (b *Breakpoints) Of(project string) Lines {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := Lines{}
	for p, lines := range b.all[project] {
		out[p] = slices.Clone(lines)
	}
	return out
}

// Set replaces the breakpoints of one file and returns the lines kept: in
// order, each once.
func (b *Breakpoints) Set(project, path string, lines []int) ([]int, error) {
	clean, err := files.Clean(path)
	// The API's paths use forward slashes on every system.
	clean = filepath.ToSlash(clean)
	if err != nil || clean == "" || clean == "." || slices.ContainsFunc(strings.Split(clean, "/"), func(s string) bool { return strings.EqualFold(s, ".git") }) {
		return nil, api.Errorf(proto.CodeInvalid, "a breakpoint needs a file in the checkout")
	}
	lines = slices.Compact(slices.Sorted(slices.Values(lines)))
	if len(lines) > 0 && lines[0] < 1 {
		return nil, api.Errorf(proto.CodeInvalid, "a line is counted from 1")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	mine := maps.Clone(b.all[project])
	if mine == nil {
		mine = Lines{}
	}
	if len(lines) == 0 {
		delete(mine, clean)
	} else {
		mine[clean] = lines
	}
	count := 0
	for _, l := range mine {
		count += len(l)
	}
	if count > proto.MaxBreakpoints {
		return nil, api.Errorf(proto.CodeTooLarge, "a project keeps at most %d breakpoints", proto.MaxBreakpoints)
	}
	all := maps.Clone(b.all)
	if len(mine) == 0 {
		delete(all, project)
	} else {
		all[project] = mine
	}
	if err := b.store.Save(all); err != nil {
		return nil, err
	}
	b.all = all
	return lines, nil
}

// Forget removes the breakpoints of projects known says are gone.
func (b *Breakpoints) Forget(known func(project string) bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	all := maps.Clone(b.all)
	maps.DeleteFunc(all, func(project string, _ Lines) bool { return !known(project) })
	if len(all) == len(b.all) {
		return nil
	}
	if err := b.store.Save(all); err != nil {
		return err
	}
	b.all = all
	return nil
}

// listed is a project's breakpoints as the methods give them, by path.
func listed(lines Lines, unplaced map[string][]int) proto.DebugBreakpoints {
	out := proto.DebugBreakpoints{Files: []proto.DebugFileBreakpoints{}}
	for _, p := range slices.Sorted(maps.Keys(lines)) {
		out.Files = append(out.Files, proto.DebugFileBreakpoints{Path: p, Lines: lines[p], Unplaced: unplaced[p]})
	}
	return out
}
