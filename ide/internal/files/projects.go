// Package files is the host's view of the disk: the saved list of projects, the
// tree, reading and saving files, watching them and searching them. A path from
// a client is always relative to a checkout of a project and cannot leave it.
package files

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

const maxProjectName = 100

// projectName says whether a trimmed name may be a project's: one line, and
// nothing a screen hides, such as a bidi override, that could make it pass
// for another project's.
func projectName(name string) bool {
	return name != "" && len(name) <= maxProjectName && !api.Hidden(name, "")
}

// defaultName is a new project's name: its folder's, without what a screen
// hides, which a folder's name may hold as a project's may not.
func defaultName(root string) string {
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if api.Hidden(string(r), "") {
			return -1
		}
		return r
	}, filepath.Base(root)))
	if name == "" {
		return "Project"
	}
	return api.Clip(name, maxProjectName)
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
	// forgotten are told the id of a closed project that is no longer kept.
	forgotten []func(id string)
}

// WhenForgotten has f told the id of each closed project that falls off the
// closed list, the oldest past maxClosed: opening its folder again makes a
// new project, so what was kept under its id can go. Each f given is told.
func (p *Projects) WhenForgotten(f func(id string)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.forgotten = append(p.forgotten, f)
}

// Known reports whether id is a project on the list or a closed one still kept.
func (p *Projects) Known(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	has := func(x proto.Project) bool { return x.ID == id }
	return slices.ContainsFunc(p.list, has) || slices.ContainsFunc(p.closed, has)
}

// OpenProjects reads the list from dir. A damaged config.json is moved aside,
// kept, and the list starts empty, so the next save does not write over it.
func OpenProjects(dir string) (*Projects, error) {
	p := &Projects{path: filepath.Join(dir, "config.json"), all: map[string]json.RawMessage{}, list: []proto.Project{}}
	if _, _, err := statefile.Recover(p.path, &p.all); err != nil {
		return nil, err
	}
	if p.all == nil {
		p.all = map[string]json.RawMessage{}
	}
	for key, v := range map[string]any{"projects": &p.list, "closedProjects": &p.closed} {
		if raw, ok := p.all[key]; ok {
			if err := json.Unmarshal(raw, v); err != nil {
				if _, err := statefile.MoveAside(p.path); err != nil {
					return nil, err
				}
				p.all, p.list, p.closed = map[string]json.RawMessage{}, nil, nil
				break
			}
		}
	}
	if p.list == nil {
		p.list = []proto.Project{}
	}
	p.forgotten = append(p.forgotten, p.dropScratch)
	return p, nil
}

// SavedConfig is config.json as it is on disk, read without changing it. A
// damaged file is an error, and stays where it is.
type SavedConfig struct{ all map[string]json.RawMessage }

// ReadConfig reads config.json in dir. A missing file reads as empty.
func ReadConfig(dir string) (SavedConfig, error) {
	c := SavedConfig{all: map[string]json.RawMessage{}}
	_, err := statefile.Load(filepath.Join(dir, "config.json"), &c.all)
	return c, err
}

// Value reads the key into v, and leaves v as it is when the key is not there.
func (c SavedConfig) Value(key string, v any) error {
	raw, ok := c.all[key]
	if !ok {
		return nil
	}
	return json.Unmarshal(raw, v)
}

// Projects is the project list.
func (c SavedConfig) Projects() ([]proto.Project, error) {
	list := []proto.Project{}
	return list, c.Value("projects", &list)
}

// write saves config.json with the keys in set changed, and keeps the change
// only if that worked. Changing p.all first and saving after left a change
// that failed to save in p.all, where the next save of any key wrote it.
func (p *Projects) write(set map[string]any) error {
	all := maps.Clone(p.all)
	for key, v := range set {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		all[key] = raw
	}
	if err := statefile.Save(p.path, all); err != nil {
		return err
	}
	p.all = all
	return nil
}

// save writes list, and closed when it is not nil, and keeps them only if
// that worked.
func (p *Projects) save(list, closed []proto.Project) error {
	set := map[string]any{"projects": list}
	if closed != nil {
		set["closedProjects"] = closed
	}
	if err := p.write(set); err != nil {
		return err
	}
	p.list = list
	if closed != nil {
		p.closed = closed
	}
	return nil
}

// Value reads another key of config.json into v, which is left as it is when
// there is none.
func (p *Projects) Value(key string, v any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return SavedConfig{p.all}.Value(key, v)
}

// SetValue writes another key of config.json. The projects' own keys are not
// set this way.
func (p *Projects) SetValue(key string, v any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.write(map[string]any{key: v})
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
		return proto.Project{}, api.Errorf(proto.CodeInvalid, "give the folder's full path, such as ~/code/app")
	}
	// Each names the path as the machine read it, with ~ filled in, and says
	// what to do: the person may have typed a path from another device.
	fi, err := os.Stat(root)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return proto.Project{}, api.Errorf(proto.CodeNotFound, "there is no folder at %s. Check the path, or use Choose folder... to pick it", root)
	case errors.Is(err, fs.ErrPermission):
		return proto.Project{}, api.Errorf(proto.CodeInvalid, "Flockdeck is not allowed to read %s. Choose a folder your account can read", root)
	case err != nil:
		return proto.Project{}, api.Errorf(proto.CodeInvalid, "%s cannot be opened. Check the path, or use Choose folder... to pick it", root)
	case !fi.IsDir():
		return proto.Project{}, api.Errorf(proto.CodeInvalid, "%s is a file. Give the folder it is in", root)
	}
	if Protected(root) {
		return proto.Project{}, errProtected
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, x := range p.list {
		if SameDir(x.Root, root) {
			return x, nil
		}
	}
	if i := slices.IndexFunc(p.closed, func(x proto.Project) bool { return SameDir(x.Root, root) }); i >= 0 {
		x := p.closed[i]
		if err := p.save(append(slices.Clone(p.list), x), slices.Delete(slices.Clone(p.closed), i, i+1)); err != nil {
			return proto.Project{}, err
		}
		return x, nil
	}
	x := proto.Project{
		ID: id.New(8), Name: defaultName(root), Root: root,
		OpenedAt: time.Now().UTC().Format(time.RFC3339),
	}
	return x, p.save(append(slices.Clone(p.list), x), nil)
}

// Rename changes a project's name, not its folder.
func (p *Projects) Rename(id, name string) (proto.Project, error) {
	name = strings.TrimSpace(name)
	if !projectName(name) {
		return proto.Project{}, api.Errorf(proto.CodeInvalid, "a name is 1 to %d visible characters on one line", maxProjectName)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	i, err := p.index(id)
	if err != nil {
		return proto.Project{}, err
	}
	list := slices.Clone(p.list)
	list[i].Name = name
	return list[i], p.save(list, nil)
}

// update changes one project and keeps the list.
func (p *Projects) update(id string, change func(*proto.Project)) (proto.Project, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i, err := p.index(id)
	if err != nil {
		return proto.Project{}, err
	}
	list := slices.Clone(p.list)
	change(&list[i])
	return list[i], p.save(list, nil)
}

// SetModel keeps the model a project's sessions start with.
func (p *Projects) SetModel(id, model string) (proto.Project, error) {
	return p.update(id, func(x *proto.Project) { x.Model = model })
}

// SetProvider keeps the provider a project's sessions start on; empty is
// Anthropic.
func (p *Projects) SetProvider(id, provider string) (proto.Project, error) {
	return p.update(id, func(x *proto.Project) { x.Provider = provider })
}

// SetSpawnAsk keeps whether a project's spawns ask the user.
func (p *Projects) SetSpawnAsk(id string, ask bool) (proto.Project, error) {
	return p.update(id, func(x *proto.Project) { x.SpawnUnasked = !ask })
}

// SetPullMode keeps how a project's pulls bring in a branch that has moved on
// as well as fallen behind; none means each such pull asks. It is kept with
// the host's list of projects, never in the repository, so every device uses
// the same one and the repository cannot choose it.
func (p *Projects) SetPullMode(id string, mode proto.PullMode) (proto.Project, error) {
	if mode != "" && mode != proto.PullMerge && mode != proto.PullRebase {
		return proto.Project{}, api.Errorf(proto.CodeInvalid, "a pull mode is merge or rebase, or none to ask")
	}
	return p.update(id, func(x *proto.Project) { x.PullMode = mode })
}

// SetFormatOnSave keeps whether the window reformats a project's files as
// they are saved.
func (p *Projects) SetFormatOnSave(id string, on bool) (proto.Project, error) {
	return p.update(id, func(x *proto.Project) { x.FormatOnSave = on })
}

// SetRerunOnSave keeps whether the window runs a project's latest tests
// again when one of its files is saved.
func (p *Projects) SetRerunOnSave(id string, on bool) (proto.Project, error) {
	return p.update(id, func(x *proto.Project) { x.RerunOnSave = on })
}

// PullMode is the project's kept pull mode, or none for an unknown project.
func (p *Projects) PullMode(id string) proto.PullMode {
	project, err := p.Get(id)
	if err != nil {
		return ""
	}
	return project.PullMode
}

// Close takes a project off the list. Nothing on disk or running changes.
func (p *Projects) Close(id string) error {
	gone, forgotten, err := p.close(id)
	for _, x := range gone {
		for _, f := range forgotten {
			f(x.ID)
		}
	}
	return err
}

// close is Close, returning the closed projects no longer kept and who to
// tell, to be told once p.mu is let go.
func (p *Projects) close(id string) ([]proto.Project, []func(string), error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i, err := p.index(id)
	if err != nil {
		return nil, nil, err
	}
	closed := append(slices.Clone(p.closed), p.list[i])
	cut := max(0, len(closed)-maxClosed)
	if err := p.save(slices.Delete(slices.Clone(p.list), i, i+1), closed[cut:]); err != nil {
		return nil, nil, err
	}
	return closed[:cut], slices.Clone(p.forgotten), nil
}

// Checkout returns the directory a client's CheckoutParams name: the project's
// root or a repository in it, one of that repository's git worktrees, or a
// worktree set of the project folder, and no other directory.
func (p *Projects) Checkout(c proto.CheckoutParams) (string, error) {
	if c.Checkout == proto.ScratchCheckout {
		return "", api.Errorf(proto.CodeInvalid, "scratch files are not in a working tree")
	}
	x, err := p.Get(c.ProjectID)
	if err != nil {
		return "", err
	}
	root, err := RepoDir(x.Root, c.Repo)
	if err != nil {
		return "", err
	}
	checkout := userPath(c.Checkout)
	if checkout == "" || checkout == root || filepath.IsAbs(checkout) && SameDir(checkout, root) {
		return root, nil
	}
	// A repository's own folder inside the project folder, as the window
	// names each one it shows, is known from the folders alone: asking git,
	// below, costs two runs of it on each read.
	if c.Repo == "" && filepath.IsAbs(checkout) {
		if rel, err := filepath.Rel(root, checkout); err == nil && filepath.IsLocal(rel) {
			if dir, err := RepoDir(root, filepath.ToSlash(rel)); err == nil {
				return dir, nil
			}
		}
	}
	trees, err := gitx.List(root)
	if err == nil {
		for _, t := range trees {
			if filepath.IsAbs(checkout) && SameDir(t.Path, checkout) {
				return filepath.Clean(t.Path), nil
			}
		}
	}
	// A session's or a terminal's folder is named by its path alone, and may
	// be a worktree set of the project folder or a worktree of a repository
	// inside it.
	if c.Repo == "" && filepath.IsAbs(checkout) {
		if SetMembers(x.Root, checkout) != nil {
			return filepath.Clean(checkout), nil
		}
		if repo, ok := RepoOf(x.Root, checkout); ok {
			c.Repo = repo
			return p.Checkout(c)
		}
	}
	return "", api.Errorf(proto.CodeNotFound, "that is not a working tree of the project")
}

// RepoOf is the repository, as a path in the project folder root, that the
// working tree at checkout belongs to, when that is a repository inside
// root rather than root's own.
func RepoOf(root, checkout string) (string, bool) {
	common, err := gitx.CommonDir(checkout)
	if err != nil || filepath.Base(common) != ".git" {
		return "", false
	}
	top, err := os.Stat(root)
	if err != nil {
		return "", false
	}
	// Folders are compared as files rather than by path: git names the
	// repository by the folder a link or junction leads to, and the project
	// may have been opened through one.
	var parts []string
	for dir := filepath.Dir(common); ; {
		if fi, err := os.Stat(dir); err == nil && os.SameFile(fi, top) {
			break
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", false
		}
		parts = append(parts, filepath.Base(dir))
		dir = up
	}
	if len(parts) == 0 {
		return "", false
	}
	slices.Reverse(parts)
	return strings.Join(parts, "/"), true
}

var errNotARepo = api.Errorf(proto.CodeNotFound, "that is not a repository of the project")

// RepoDir is the folder of the repository repo names in the project folder
// root, as proto.CheckoutParams.Repo does: root itself when repo is empty,
// else a folder inside root, reached through no link or junction, that holds
// a .git folder of its own. A linked worktree or a submodule, whose .git is a
// file, is not one. Its folders are named as they are on disk.
func RepoDir(root, repo string) (string, error) {
	dir, _, err := findRepo(root, repo)
	return dir, err
}

// CanonicalRepo is repo, a repository of the project folder root as RepoDir
// takes it, with each folder named as it is on disk: where case is ignored,
// "API" is the repository api, and every answer and event names it so.
func CanonicalRepo(root, repo string) (string, error) {
	_, name, err := findRepo(root, repo)
	return name, err
}

// findRepo is RepoDir and CanonicalRepo.
func findRepo(root, repo string) (dir, name string, err error) {
	if repo == "" {
		return root, "", nil
	}
	if strings.Contains(repo, "\\") || !filepath.IsLocal(filepath.FromSlash(repo)) {
		return "", "", errNotARepo
	}
	dir = root
	var names []string
	for _, part := range strings.Split(repo, "/") {
		if part == "" || part == "." || part == ".." || isGitName(part) {
			return "", "", errNotARepo
		}
		if fi, err := os.Lstat(filepath.Join(dir, part)); err != nil || fi.Mode().Type() != fs.ModeDir {
			return "", "", errNotARepo
		}
		if part, err = diskName(dir, part); err != nil {
			return "", "", errNotARepo
		}
		dir = filepath.Join(dir, part)
		names = append(names, part)
	}
	if Protected(dir) {
		return "", "", errProtected
	}
	if fi, err := os.Lstat(filepath.Join(dir, ".git")); err != nil || fi.Mode().Type() != fs.ModeDir {
		return "", "", errNotARepo
	}
	return dir, strings.Join(names, "/"), nil
}

// SameDir says whether a and b are one folder, compared as files: a path
// through a link or in another case is the folder it leads to.
func SameDir(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}
