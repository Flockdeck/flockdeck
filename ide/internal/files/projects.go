// Package files is the host's view of the disk: the saved list of projects, the
// tree, reading and saving files, watching them and searching them. A path from
// a client is always relative to a checkout of a project and cannot leave it.
package files

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
	"github.com/jmwri/flockdeck/internal/store"
)

const maxProjectName = 100

// projectName says whether a trimmed name may be a project's: one line, and
// nothing a screen hides, such as a bidi override, that could make it pass
// for another project's.
func projectName(name string) bool {
	return name != "" && len(name) <= maxProjectName && !api.Hidden(name, "")
}

// maxClosed is how many closed projects are remembered.
const maxClosed = 100

// Projects is the saved list of projects, kept under "projects" in
// config.json. The file's other keys are kept as they are.
type Projects struct {
	path string

	mu   sync.Mutex
	all  map[string]json.RawMessage
	list []proto.Project
	// closed are projects taken off the list, kept so that opening the folder
	// again gives the same id, and with it the sessions and shells still held.
	closed []proto.Project
	// imported is how many projects ImportOld added and no client has been
	// told of yet.
	imported int
}

// OpenProjects reads the list from dir. A config.json that cannot be read is an
// error rather than an empty list, which the next save would write over it.
func OpenProjects(dir string) (*Projects, error) {
	p := &Projects{path: filepath.Join(dir, "config.json"), all: map[string]json.RawMessage{}, list: []proto.Project{}}
	b, err := os.ReadFile(p.path)
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &p.all); err != nil {
		return nil, fmt.Errorf("config.json is damaged: %w", err)
	}
	if raw, ok := p.all["projects"]; ok {
		if err := json.Unmarshal(raw, &p.list); err != nil {
			return nil, fmt.Errorf("config.json is damaged: %w", err)
		}
	}
	if raw, ok := p.all["closedProjects"]; ok {
		if err := json.Unmarshal(raw, &p.closed); err != nil {
			return nil, fmt.Errorf("config.json is damaged: %w", err)
		}
	}
	if p.list == nil {
		p.list = []proto.Project{}
	}
	return p, nil
}

// save writes list and keeps it only if that worked.
func (p *Projects) save(list []proto.Project) error {
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	p.all["projects"] = raw
	b, err := json.MarshalIndent(p.all, "", "  ")
	if err != nil {
		return err
	}
	if err := store.WriteAtomic(p.path, b); err != nil {
		return err
	}
	p.list = list
	return nil
}

// Value reads another key of config.json into v, which is left as it is when
// there is none.
func (p *Projects) Value(key string, v any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	raw, ok := p.all[key]
	if !ok {
		return nil
	}
	return json.Unmarshal(raw, v)
}

// SetValue writes another key of config.json. The projects' own keys are not
// set this way.
func (p *Projects) SetValue(key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	before, had := p.all[key]
	p.all[key] = raw
	if err := p.save(p.list); err != nil {
		if had {
			p.all[key] = before
		} else {
			delete(p.all, key)
		}
		return err
	}
	return nil
}

// List returns the projects in the order they were first opened.
func (p *Projects) List() []proto.Project {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.list)
}

// Closed returns the projects taken off the list that are remembered, the
// most recently closed last. A closed project's sessions can still be
// running; opening its root again brings it back with the same id.
func (p *Projects) Closed() []proto.Project {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.closed)
}

func (p *Projects) index(id string) (int, error) {
	i := slices.IndexFunc(p.list, func(x proto.Project) bool { return x.ID == id })
	if i < 0 {
		return 0, api.Errorf(proto.CodeNotFound, "that project is not open")
	}
	return i, nil
}

// Get returns one project.
func (p *Projects) Get(id string) (proto.Project, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i, err := p.index(id)
	if err != nil {
		return proto.Project{}, err
	}
	return p.list[i], nil
}

// Open adds the folder at path, or returns the project already open on it.
func (p *Projects) Open(path string) (proto.Project, error) {
	root := userPath(path)
	if !filepath.IsAbs(root) {
		return proto.Project{}, api.Errorf(proto.CodeInvalid, "give the folder's full path")
	}
	fi, err := os.Stat(root)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return proto.Project{}, api.Errorf(proto.CodeNotFound, "there is no folder at that path")
	case err != nil:
		return proto.Project{}, api.Errorf(proto.CodeInvalid, "that folder cannot be opened")
	case !fi.IsDir():
		return proto.Project{}, api.Errorf(proto.CodeInvalid, "that path is a file, not a folder")
	}
	if Protected(root) {
		return proto.Project{}, errProtected
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, x := range p.list {
		if sameDir(x.Root, root) {
			return x, nil
		}
	}
	if i := slices.IndexFunc(p.closed, func(x proto.Project) bool { return sameDir(x.Root, root) }); i >= 0 {
		x := p.closed[i]
		before := p.closed
		if err := p.setClosed(slices.Delete(slices.Clone(p.closed), i, i+1)); err != nil {
			return proto.Project{}, err
		}
		if err := p.save(append(slices.Clone(p.list), x)); err != nil {
			p.closed = before
			return proto.Project{}, err
		}
		return x, nil
	}
	x := proto.Project{
		ID: id.New(8), Name: filepath.Base(root), Root: root,
		OpenedAt: time.Now().UTC().Format(time.RFC3339),
	}
	return x, p.save(append(slices.Clone(p.list), x))
}

// Rename changes a project's name, not its folder.
func (p *Projects) Rename(id, name string) (proto.Project, error) {
	name = strings.TrimSpace(name)
	if !projectName(name) {
		return proto.Project{}, api.Errorf(proto.CodeInvalid, "a name is 1 to %d characters on one line, with none a screen would not show", maxProjectName)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	i, err := p.index(id)
	if err != nil {
		return proto.Project{}, err
	}
	list := slices.Clone(p.list)
	list[i].Name = name
	return list[i], p.save(list)
}

// SetModel keeps the model a project's sessions start with.
func (p *Projects) SetModel(id, model string) (proto.Project, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i, err := p.index(id)
	if err != nil {
		return proto.Project{}, err
	}
	list := slices.Clone(p.list)
	list[i].Model = model
	return list[i], p.save(list)
}

// SetSpawnAsk keeps whether a project's spawns ask the user.
func (p *Projects) SetSpawnAsk(id string, ask bool) (proto.Project, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i, err := p.index(id)
	if err != nil {
		return proto.Project{}, err
	}
	list := slices.Clone(p.list)
	list[i].SpawnUnasked = !ask
	return list[i], p.save(list)
}

// setClosed changes what the next save writes under "closedProjects".
func (p *Projects) setClosed(closed []proto.Project) error {
	raw, err := json.Marshal(closed)
	if err != nil {
		return err
	}
	p.all["closedProjects"], p.closed = raw, closed
	return nil
}

// Close takes a project off the list. Nothing on disk or running changes.
func (p *Projects) Close(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	i, err := p.index(id)
	if err != nil {
		return err
	}
	closed := append(slices.Clone(p.closed), p.list[i])
	if err := p.setClosed(closed[max(0, len(closed)-maxClosed):]); err != nil {
		return err
	}
	return p.save(slices.Delete(slices.Clone(p.list), i, i+1))
}

// Checkout returns the directory a client's CheckoutParams name: the project's
// root, or one of its git worktrees and no other directory.
func (p *Projects) Checkout(c proto.CheckoutParams) (string, error) {
	x, err := p.Get(c.ProjectID)
	if err != nil {
		return "", err
	}
	checkout := userPath(c.Checkout)
	if checkout == "" || checkout == x.Root || filepath.IsAbs(checkout) && sameDir(checkout, x.Root) {
		return x.Root, nil
	}
	trees, err := gitx.List(x.Root)
	if err == nil {
		for _, t := range trees {
			if filepath.IsAbs(checkout) && sameDir(t.Path, checkout) {
				return filepath.Clean(t.Path), nil
			}
		}
	}
	return "", api.Errorf(proto.CodeNotFound, "that is not a working tree of the project")
}

func sameDir(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}
