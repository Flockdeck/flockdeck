// Package spawn lets a session whose role allows it start helper sessions, wait
// for them and read what they answered. A helper's final answer returns to the
// session that started it, and there is no other messaging.
package spawn

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/diskroom"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/internal/vcs"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
	"github.com/jmwri/flockdeck/internal/store"
)

const (
	// maxChildren is how many helpers of one session may run at once, maxAll
	// how many helpers in all, and maxDepth how far helpers of helpers go.
	maxChildren = 4
	maxAll      = 8
	maxDepth    = 2

	maxTask = 16 << 10
	// maxAnswer is the most of a final answer that is kept, and maxHandover
	// of what one turn is handed.
	maxAnswer   = 64 << 10
	maxHandover = 32 << 10

	askFor = 5 * time.Minute
	// quiet is how long a working helper may say nothing before it is
	// "unknown": Esc sends no event.
	quiet   = 10 * time.Minute
	maxWait = 9 * time.Minute
	// A helper has no window yet, so its terminal starts at this size.
	helperCols, helperRows = 120, 32
)

// Sessions is what spawn needs of the session manager.
type Sessions interface {
	// Caller is the session a launch belongs to.
	Caller(sessionID, launchID string) (proto.Session, error)
	List() []proto.Session
	StartHelper(ctx context.Context, p proto.SessionStartParams, parentID string) (proto.Session, error)
	// Asking says the user is, or no longer is, asked about a session's spawn.
	Asking(sessionID string, asking bool)
}

// record is results/<child>.json.
type record struct {
	proto.Result
	ParentID string `json:"parentId"`
	Name     string `json:"name"`
	Checkout string `json:"checkout"`
	Base     string `json:"base"` // the commit it started from
	// Bases is, for a helper in a worktree set, the commit each repository's
	// worktree started from, by the repository's path; Base is then "".
	Bases map[string]string `json:"bases,omitempty"`
	// Own says the helper has a worktree of its own, so every commit made
	// there since Base is its.
	Own bool `json:"own,omitempty"`
	// OwnBranch is the branch its own worktree was made on, known before it
	// answers, when Branch is read.
	OwnBranch string `json:"ownBranch,omitempty"`
	// Dirty is what was already changed in a shared folder when the helper
	// started: path to a hash of its content, empty for a deleted file.
	Dirty map[string]string `json:"dirty,omitempty"`
	// Stopping is that the helper stopped with FinalMessage and what it
	// changed is still to be read: kept before git is asked, so that a host
	// that stops first finishes storing the answer when it starts again.
	Stopping bool `json:"stopping,omitempty"`
	// Unread is why what the helper changed could not all be read, as when
	// its folder was deleted under it.
	Unread string `json:"unread,omitempty"`
}

type child struct {
	record
	lastEvent time.Time
	state     proto.SessionState
	waiting   proto.WaitKind
	// limit is what a limited helper ran into.
	limit  *proto.SessionLimit
	finish int // counts finishes, so that an old one is not stored late
	// begun says the helper started on its task: it worked since it was
	// started, or a host before this one saw it unfinished. Idle with no
	// answer then, its turn stopped part way.
	begun bool
}

type ask struct {
	proto.SpawnRequest
	answer chan bool
	closed bool // no answer is taken any more; guarded by Team.mu
}

// Team holds the helpers.
type Team struct {
	dir       string
	roles     *Roles
	project   func(id string) (proto.Project, error)
	broadcast func(string, any)
	log       *log.Logger
	sessions  Sessions
	checkout  Checkout
	made      func(ids []string, session string)
	providers Providers

	mu       sync.Mutex
	children map[string]*child
	asks     []*ask
	starting map[string]int // helpers being started, by parent
	moved    chan struct{}  // closed and replaced when a child changes
	now      func() time.Time
	askFor   time.Duration
	timedOut func()         // if set, called when a question times out; for a test
	bg       sync.WaitGroup // answers being stored

	// disk is told of results the disk refused. unsaved holds the helpers
	// whose record is still to be written, tried again every retryEvery.
	disk       *diskroom.Watch
	unsaved    map[string]bool
	retry      *time.Timer
	retryEvery time.Duration
}

// Options configures a Team.
type Options struct {
	StateDir  string
	Roles     *Roles
	Project   func(id string) (proto.Project, error)
	Broadcast func(string, any)
	Log       *log.Logger
	// Checkout reads what helpers changed. Nil means Git.
	Checkout Checkout
	// Made is told the commits a helper with a worktree of its own made, with
	// its name. It may be nil.
	Made func(ids []string, session string)
	// Providers finds the provider a helper is asked to run on. It may be
	// nil: helpers then run on Anthropic.
	Providers Providers
	// Disk is told of results the disk refused to keep. It may be nil.
	Disk *diskroom.Watch
}

// Providers finds a provider by its id or name.
type Providers interface {
	Lookup(idOrName string) (provider.Provider, error)
}

// Open reads the stored results.
func Open(o Options) (*Team, error) {
	if o.Broadcast == nil {
		o.Broadcast = func(string, any) {}
	}
	if o.Log == nil {
		o.Log = log.New(io.Discard, "", 0)
	}
	if o.Checkout == nil {
		o.Checkout = Git{}
	}
	t := &Team{
		dir: filepath.Join(o.StateDir, "results"), roles: o.Roles, project: o.Project,
		broadcast: o.Broadcast, log: o.Log, checkout: o.Checkout, made: o.Made, providers: o.Providers, children: map[string]*child{}, starting: map[string]int{},
		moved: make(chan struct{}), now: time.Now, askFor: askFor,
		disk: o.Disk, unsaved: map[string]bool{}, retryEvery: retrySave,
	}
	if err := os.MkdirAll(t.dir, 0o700); err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(t.dir, "*.json"))
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		var r record
		data, err := os.ReadFile(f)
		if err == nil {
			err = json.Unmarshal(data, &r)
		}
		if err != nil || r.SessionID == "" {
			// Moved aside, so the host's notice names it and it is not read
			// again at every start.
			if _, err := statefile.MoveAside(f); err != nil {
				o.Log.Printf("spawn: %s is not a result: %v", f, err)
			}
			continue
		}
		t.children[r.SessionID] = &child{record: r, state: proto.StateUnknown, begun: r.FinishedAt == "" && !r.Stopping}
	}
	return t, nil
}

// keepFor is how long a finished helper's record is kept once its parent
// session is gone.
const keepFor = 7 * 24 * time.Hour

// Bind gives the team the sessions it starts helpers in. It is called once,
// before anything else, and forgets the helpers nobody can ask about any more,
// as each helper that finishes later does.
func (t *Team) Bind(s Sessions) {
	t.sessions = s
	t.prune()
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, c := range t.children {
		if c.Stopping && c.FinishedAt == "" {
			t.bg.Add(1)
			go t.finished(c, c.finish, c.FinalMessage, c.Checkout, c.Base, c.Bases, c.Dirty)
		}
	}
}

// keepRead is how many finished helpers whose answers it has read a session
// that is still listed keeps, the newest.
const keepRead = 20

// prune drops the records of helpers that finished more than keepFor ago and
// whose parent session is gone, and those of a listed parent past its keepRead
// newest read ones, so that they do not pile up in the state directory and in
// every team.changed while a lead runs for weeks. A helper that is itself
// still listed, one resumed by hand say, is kept, and so is an answer its
// parent has not read.
func (t *Team) prune() {
	listed := map[string]bool{}
	for _, s := range t.sessions.List() {
		listed[s.ID] = true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	read := map[string][]*child{} // by parent, of the listed parents
	for id, c := range t.children {
		finished, err := time.Parse(time.RFC3339, c.FinishedAt)
		switch {
		case err != nil || listed[id]:
		case listed[c.ParentID]:
			if c.ReadByParent && !c.Stopping {
				read[c.ParentID] = append(read[c.ParentID], c)
			}
		case t.now().Sub(finished) > keepFor:
			t.forget(id)
		}
	}
	for _, done := range read {
		slices.SortFunc(done, func(a, b *child) int { return finishedAt(b).Compare(finishedAt(a)) })
		for _, c := range done[min(len(done), keepRead):] {
			t.forget(c.SessionID)
		}
	}
}

// finishedAt is when c finished, which prune has read already.
func finishedAt(c *child) time.Time {
	at, _ := time.Parse(time.RFC3339, c.FinishedAt)
	return at
}

// forget drops the record of the helper with id, file first. The caller holds
// t.mu.
func (t *Team) forget(id string) {
	err := os.Remove(filepath.Join(t.dir, filepath.Base(id)+".json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.log.Printf("spawn: removing an old result: %v", err)
		return
	}
	delete(t.children, id)
	delete(t.unsaved, id)
}

// MaySpawn says whether a role's sessions get the tools.
func (t *Team) MaySpawn(roleID string) bool {
	r, ok := t.roles.Get(roleID)
	return ok && r.MaySpawn
}

// Role returns a role.
func (t *Team) Role(id string) (proto.AgentRole, bool) { return t.roles.Get(id) }

// save writes a child's record. The caller holds t.mu.
func (t *Team) save(c *child) {
	data, err := json.Marshal(c.record)
	if err == nil {
		err = store.WriteAtomic(filepath.Join(t.dir, filepath.Base(c.SessionID)+".json"), data)
	}
	if err == nil {
		if t.unsaved[c.SessionID] {
			delete(t.unsaved, c.SessionID)
			t.disk.Wrote()
		}
		return
	}
	// Tried again until the disk takes it: a helper's answer kept only in
	// memory would be gone at the next start.
	if !t.disk.Refused("a helper's result", err) && !t.unsaved[c.SessionID] {
		t.log.Printf("spawn: saving a result: %v", err)
	}
	t.unsaved[c.SessionID] = true
	if t.retry == nil {
		t.retry = time.AfterFunc(t.retryEvery, t.saveAgain)
	}
}

// retrySave is how often results the disk refused are tried again.
const retrySave = 5 * time.Second

// saveAgain writes the results still unsaved.
func (t *Team) saveAgain() {
	defer guard.Recover("saving helpers' results again")
	t.mu.Lock()
	defer t.mu.Unlock()
	t.retry = nil
	for id := range t.unsaved {
		if c, ok := t.children[id]; ok {
			t.save(c)
		} else {
			delete(t.unsaved, id)
		}
	}
}

// changed wakes the waiters and tells clients. The caller holds t.mu.
func (t *Team) changed() {
	close(t.moved)
	t.moved = make(chan struct{})
	t.broadcast("team.changed", t.state())
}

// state is the helpers and the questions open. The caller holds t.mu.
func (t *Team) state() proto.TeamState {
	s := proto.TeamState{Helpers: []proto.Helper{}, Pending: []proto.SpawnRequest{}, PerSession: maxChildren, OnComputer: maxAll}
	for _, c := range t.children {
		s.Helpers = append(s.Helpers, proto.Helper{
			SessionID: c.SessionID, ParentID: c.ParentID, Name: c.Name, State: t.stateOf(c),
			Finished: c.FinishedAt != "", ReadByParent: c.ReadByParent, Worktrees: c.worktrees(),
			Checkout: c.ownCheckout(), Branch: c.ownBranch(),
		})
	}
	slices.SortFunc(s.Helpers, func(a, b proto.Helper) int { return strings.Compare(a.SessionID, b.SessionID) })
	for _, a := range t.asks {
		s.Pending = append(s.Pending, a.SpawnRequest)
	}
	return s
}

// ownCheckout is the helper's own worktree, or its worktree set's folder:
// "" for one that works in its parent's folder, whose work is the parent's.
func (c *child) ownCheckout() string {
	if !c.Own {
		return ""
	}
	return c.Checkout
}

// ownBranch is the branch of the helper's own worktree: the one it answered
// on, else the one it was started on.
func (c *child) ownBranch() string {
	if !c.Own {
		return ""
	}
	return cmp.Or(c.Branch, c.OwnBranch)
}

// Tree is what team.tree answers.
func (t *Team) Tree() proto.TeamState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state()
}

// status is what a parent is told a helper is doing.
func (t *Team) status(c *child) string {
	state := t.stateOf(c)
	switch {
	case state == proto.StateWaiting && c.waiting == proto.WaitStartup:
		return "waiting on a startup prompt in its pane"
	case state == proto.StateLimited:
		return limitText(c.limit)
	}
	return string(state)
}

func (t *Team) stateOf(c *child) proto.SessionState {
	if c.state == proto.StateWorking && !c.lastEvent.IsZero() && t.now().Sub(c.lastEvent) > quiet {
		return proto.StateUnknown
	}
	return c.state
}

// Event takes an event of a session: its state now, and its final answer when
// it has finished. It is called with the session manager locked, so it must not
// call back into it.
func (t *Team) Event(s proto.Session, final string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.children[s.ID]
	if c == nil {
		return
	}
	c.lastEvent = t.now()
	was, waiting, name := c.state, c.waiting, c.Name
	c.state, c.waiting, c.Name, c.limit = s.State, s.WaitingFor, s.Name, s.Limit
	c.begun = c.begun || s.State == proto.StateWorking
	switch {
	// A helper that ran out of Claude usage has stopped as well: its parent
	// is told, with what it did so far, so it can have it moved or wait.
	case (s.State == proto.StateFinished || s.State == proto.StateLimited) && was != s.State:
		if len(final) > maxAnswer {
			final = strings.ToValidUTF8(final[:maxAnswer], "") + "\n[cut]"
		}
		// The answer is not ready until git has been asked, which is not
		// done here: the session manager is locked.
		c.finish++
		c.FinishedAt, c.FinalMessage, c.Stopping = "", final, true
		t.save(c)
		t.bg.Add(1)
		go t.finished(c, c.finish, final, c.Checkout, c.Base, c.Bases, c.Dirty)
	case was == s.State && waiting == s.WaitingFor && name == s.Name:
		return
	}
	t.changed()
}

// finished stores a helper's answer with what it changed.
func (t *Team) finished(c *child, finish int, final, checkout, base string, bases, dirty map[string]string) {
	defer guard.Recover("storing a helper's answer")
	defer t.bg.Done()
	ctx := context.Background()
	var branch string
	var commits, files, made []string
	var err error
	if len(bases) > 0 {
		branch, commits, files, made, err = t.setChanges(ctx, checkout, bases)
	} else {
		branch, commits, files, err = t.checkout.Changes(ctx, checkout, base)
		files = slices.DeleteFunc(files, func(name string) bool {
			before, ok := dirty[name]
			return ok && t.checkout.Hash(checkout, name) == before
		})
		if c.Own && base != "" {
			var merr error
			if made, merr = t.checkout.Made(ctx, checkout, base); merr != nil && err == nil {
				err = merr
			}
		}
	}
	unread := ""
	if err != nil {
		t.log.Printf("spawn: what %s changed could not all be read: %v", checkout, err)
		unread = err.Error()
		if _, serr := os.Stat(checkout); errors.Is(serr, fs.ErrNotExist) {
			unread = "its folder " + checkout + " is gone"
		}
	}
	if t.made == nil {
		made = nil
	}
	t.mu.Lock()
	if c.finish != finish {
		t.mu.Unlock()
		return
	}
	c.FinalMessage, c.ReadByParent, c.Stopping, c.Unread = final, false, false, unread
	c.FinishedAt = t.now().UTC().Format(time.RFC3339)
	c.Branch, c.Commits, c.Files = branch, commits, files
	name := c.Name
	t.save(c)
	t.changed()
	t.mu.Unlock()
	if len(made) > 0 {
		t.made(made, name)
	}
	// A host that runs for weeks would otherwise keep every helper teams
	// ever had, and send them all in each team.changed.
	t.prune()
}

// headUnread is the error of a helper not started because git did not say
// what its folder has checked out.
func headUnread(err error) error {
	return fmt.Errorf("the helper was not started: git did not say what the folder has checked out, so its changes could not be told apart (%w); try again", err)
}

// SpawnArgs are the arguments of the spawn tool.
type SpawnArgs struct {
	Task     string `json:"task"`
	Worktree string `json:"worktree"` // a new branch; empty shares the caller's folder
	// Repos is the repositories the new branch's worktree is of, as paths in
	// the project folder, when that folder holds several: one, or two or more
	// for a worktree set.
	Repos []string `json:"repos"`
	Model string   `json:"model"`
	// Provider is a provider's id or name; empty is the role's, or else the
	// one this session runs on.
	Provider string `json:"provider"`
	Role     string `json:"role"`
}

// Spawn starts a helper of the calling session and returns its id.
func (t *Team) Spawn(ctx context.Context, parent proto.Session, a SpawnArgs) (string, error) {
	if !t.MaySpawn(parent.RoleID) {
		return "", errors.New("this session's role may not start helpers")
	}
	if a.Role == "" {
		a.Role = "worker"
	}
	role, ok := t.roles.Find(a.Role)
	if !ok {
		return "", fmt.Errorf("there is no role %q", a.Role)
	}
	a.Task = strings.TrimSpace(a.Task)
	if a.Task == "" || len(a.Task) > maxTask {
		return "", fmt.Errorf("a task is 1 to %d KB of text", maxTask>>10)
	}
	on, err := t.provider(cmp.Or(a.Provider, role.Provider, parent.Provider))
	if err != nil {
		return "", err
	}
	a.Provider = on.ID
	if a.Model == "" {
		a.Model = helperModel(on, role, parent)
	}
	// What the user is shown must be what runs.
	if api.Hidden(a.Task, "\n\r\t") || api.Hidden(a.Worktree, "") || len(a.Worktree) > 200 || slices.ContainsFunc(a.Repos, func(r string) bool { return api.Hidden(r, "") || len(r) > 400 }) {
		return "", errors.New("the task, branch or repository name contains invisible characters")
	}
	if !provider.ValidModel(a.Model) {
		return "", errors.New("that is not a model name")
	}
	project, err := t.project(parent.ProjectID)
	if err != nil {
		return "", err
	}
	if a.Worktree == "" {
		a.Repos = nil
	} else if a.Repos, err = helperRepos(project, parent, a.Repos); err != nil {
		return "", err
	}
	if err := t.reserve(parent.ID); err != nil {
		return "", err
	}
	defer func() {
		t.mu.Lock()
		t.starting[parent.ID]--
		t.mu.Unlock()
	}()
	if !project.SpawnUnasked {
		if err := t.approve(ctx, parent, a, on); err != nil {
			return "", err
		}
	}
	at := proto.CheckoutParams{ProjectID: parent.ProjectID, Checkout: parent.Checkout}
	from := parent.Checkout
	var set []string
	var bases map[string]string
	switch len(a.Repos) {
	case 0:
	case 1:
		// The worktree is made beside the repository named, which the
		// helper's commits are counted from.
		at = proto.CheckoutParams{ProjectID: parent.ProjectID, Repo: a.Repos[0]}
		from = filepath.Join(project.Root, filepath.FromSlash(a.Repos[0]))
	default:
		// A worktree set is made from the project folder, and each of its
		// worktrees counts commits from its own repository.
		at, set = proto.CheckoutParams{ProjectID: parent.ProjectID}, a.Repos
		bases = make(map[string]string, len(set))
		for _, r := range set {
			if bases[r], err = t.checkout.Head(ctx, filepath.Join(project.Root, filepath.FromSlash(r))); err != nil {
				return "", headUnread(err)
			}
		}
	}
	// What the helper's commits are counted from. Started without it, the
	// helper would be reported to have changed nothing.
	var base string
	if bases == nil {
		if base, err = t.checkout.Head(ctx, from); err != nil {
			return "", headUnread(err)
		}
	}
	var dirty map[string]string
	if a.Worktree == "" {
		dirty = t.dirtyAt(ctx, parent.Checkout, base)
	}
	// The session may have ended while the user was asked, or git was, and its
	// request not have been cancelled yet. Asked or not, its helper is not
	// started.
	if !t.running()[parent.ID] {
		return "", errParentGone
	}
	s, err := t.sessions.StartHelper(context.WithoutCancel(ctx), proto.SessionStartParams{
		CheckoutParams: at,
		Prompt:         a.Task, Model: a.Model, Provider: a.Provider, NewBranch: a.Worktree, Repos: set, RoleID: role.ID, Cols: helperCols, Rows: helperRows,
		// A helper may do no more unasked than the session that started it,
		// and thinks as hard as it does.
		PermissionMode: modeNow(parent), Effort: parent.Effort,
	}, parent.ID)
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := &child{
		record: record{
			Result:   proto.Result{SessionID: s.ID, Commits: []string{}, Files: []string{}},
			ParentID: parent.ID, Name: s.Name, Checkout: s.Checkout, Base: base, Bases: bases, Dirty: dirty, Own: a.Worktree != "", OwnBranch: a.Worktree,
		},
		state: s.State, lastEvent: t.now(),
	}
	t.children[s.ID] = c
	t.save(c)
	t.changed()
	return s.ID, nil
}

// provider is the provider with this id or name; empty is Anthropic.
func (t *Team) provider(idOrName string) (provider.Provider, error) {
	if provider.IsDefaultID(idOrName) || t.providers == nil {
		if !provider.IsDefaultID(idOrName) {
			return provider.Provider{}, fmt.Errorf("there is no provider %q", idOrName)
		}
		return provider.Anthropic(), nil
	}
	return t.providers.Lookup(idOrName)
}

// helperModel is the model of a helper on provider on when the spawn named
// none. A helper on its parent's provider runs what its parent runs, not the
// provider's or Claude's default; on Anthropic a role's model comes first.
// On another provider an empty model leaves the provider's own.
func helperModel(on provider.Provider, role proto.AgentRole, parent proto.Session) string {
	parentsModel := ""
	if on.ID == cmp.Or(parent.Provider, provider.DefaultID) {
		parentsModel = parent.Model
	}
	if on.IsDefault() {
		return cmp.Or(role.Model, parentsModel)
	}
	return parentsModel
}

// modeNow is the permission mode the session is in, or was started in when no
// hook has said.
func modeNow(s proto.Session) string {
	if s.Mode != "" {
		return s.Mode
	}
	return s.PermissionMode
}

// reserve counts a helper about to start against the limits.
func (t *Team) reserve(parentID string) error {
	running := t.running()
	t.mu.Lock()
	defer t.mu.Unlock()
	mine, all := t.starting[parentID], 0
	for _, n := range t.starting {
		all += n
	}
	// done is the helpers that answered and still run: ending one frees its place.
	var done []string
	for id, c := range t.children {
		if running[id] {
			all++
			if c.ParentID == parentID {
				mine++
				if c.FinishedAt != "" {
					done = append(done, c.Name)
				}
			}
		}
	}
	slices.Sort(done)
	depth := 0
	for c := t.children[parentID]; c != nil && depth < maxDepth; c = t.children[c.ParentID] {
		depth++
	}
	switch {
	case depth >= maxDepth:
		return fmt.Errorf("helpers can only be nested %d deep", maxDepth)
	case mine >= maxChildren && len(done) > 0:
		return fmt.Errorf("%d helpers of this session are running, which is the limit. %s finished and still running: ask the user to end %s in Team to free a place", maxChildren, strings.Join(done, ", "), map[bool]string{true: "it", false: "one"}[len(done) == 1])
	case mine >= maxChildren:
		return fmt.Errorf("%d helpers of this session are running, which is the limit, and none has finished: wait for one with the wait tool, or ask the user to end one in Team", maxChildren)
	case all >= maxAll:
		return fmt.Errorf("%d helpers are running on this machine, which is the limit", maxAll)
	}
	t.starting[parentID]++
	return nil
}

// running is the sessions that have a process. It must not be called with t.mu
// held.
func (t *Team) running() map[string]bool {
	out := map[string]bool{}
	for _, s := range t.sessions.List() {
		if s.State != proto.StateExited && s.PID != 0 {
			out[s.ID] = true
		}
	}
	return out
}

// approve asks the user, and refuses when nobody answers in time.
func (t *Team) approve(ctx context.Context, parent proto.Session, a SpawnArgs, on provider.Provider) error {
	q := &ask{
		SpawnRequest: proto.SpawnRequest{
			ID: id.New(8), ParentID: parent.ID, Parent: parent.Name, ProjectID: parent.ProjectID,
			Task: a.Task, Worktree: a.Worktree, Repos: a.Repos, Model: a.Model, Role: a.Role, Mode: modeNow(parent),
		},
		answer: make(chan bool, 1),
	}
	// The user is shown the provider when it is not Anthropic, with the
	// model it will run, and when it is not the parent's, so a helper of a
	// session on a local model never moves to paid Anthropic unseen.
	if !on.IsDefault() || on.ID != cmp.Or(parent.Provider, provider.DefaultID) {
		q.Provider = on.Name
	}
	if !on.IsDefault() {
		q.Model = cmp.Or(a.Model, on.Model)
	}
	t.mu.Lock()
	t.asks = append(t.asks, q)
	t.changed()
	t.mu.Unlock()
	// The parent waits on the user, not on work, while it is asked.
	t.sessions.Asking(parent.ID, true)
	defer func() {
		t.mu.Lock()
		t.asks = slices.DeleteFunc(t.asks, func(x *ask) bool { return x == q })
		t.changed()
		t.mu.Unlock()
		t.sessions.Asking(parent.ID, false)
	}()
	timer := time.NewTimer(t.askFor)
	defer timer.Stop()
	refused := errors.New("the user refused to start this helper")
	select {
	case yes := <-q.answer:
		if yes {
			return nil
		}
		return refused
	case <-timer.C:
		if t.timedOut != nil {
			t.timedOut()
		}
		yes, answered := t.close(q)
		switch {
		case !answered:
			return errors.New("nobody answered, so the helper was refused")
		case yes:
			return nil
		}
		return refused
	case <-ctx.Done():
		// The session that asked has gone, so nothing is started whatever
		// the answer.
		t.close(q)
		return ctx.Err()
	}
}

// close stops q taking answers, and returns the one given before it did, if
// any. Approve answers only a question that is not closed, under the same
// lock, so an answer it accepted is never one nobody reads.
func (t *Team) close(q *ask) (yes, answered bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	q.closed = true
	select {
	case yes = <-q.answer:
		return yes, true
	default:
		return false, false
	}
}

// errParentGone refuses a spawn whose session ended before its helper started.
var errParentGone = errors.New("the session that asked for this helper has ended, so it was not started")

// Approve answers a question about a spawn. A yes for a session that has
// ended since it asked is refused, so whoever answered hears that nothing
// starts.
func (t *Team) Approve(id string, allow bool) error {
	running := t.running()
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, q := range t.asks {
		if q.ID == id && !q.closed {
			if allow && !running[q.ParentID] {
				return api.Errorf(proto.CodeConflict, "%s", errParentGone.Error())
			}
			select {
			case q.answer <- allow:
				return nil
			default:
			}
		}
	}
	return api.Errorf(proto.CodeConflict, "that question is no longer open")
}

// mine is a helper of parentID. The caller holds t.mu.
func (t *Team) mine(parentID, id string) (*child, error) {
	c := t.children[id]
	if c == nil || c.ParentID != parentID {
		return nil, fmt.Errorf("%q is not a helper of this session", id)
	}
	return c, nil
}

// Register adds the team methods. record writes a change to the audit log.
func Register(srv *api.Server, t *Team, record func(ctx context.Context, action, target string)) {
	roles := func() proto.RoleList { return proto.RoleList{Roles: t.roles.List()} }
	srv.Handle("team.roles.list", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.RoleList, error) {
		return roles(), nil
	}))
	srv.Handle("team.roles.save", api.Func(func(ctx context.Context, _ *api.Conn, p proto.AgentRole) (proto.RoleList, error) {
		// A role names a provider there is, by id; Anthropic is none.
		if p.Provider != "" {
			on, err := t.provider(p.Provider)
			if err != nil {
				return proto.RoleList{}, api.Errorf(proto.CodeInvalid, "there is no provider %q; choose one in Settings > Providers", p.Provider)
			}
			p.Provider = on.ID
			if on.IsDefault() {
				p.Provider = ""
			}
		}
		if err := t.roles.Save(p); err != nil {
			return proto.RoleList{}, err
		}
		record(ctx, "role_save", p.Name)
		return roles(), nil
	}))
	srv.Handle("team.roles.delete", api.Func(func(ctx context.Context, _ *api.Conn, p proto.IDParams) (proto.RoleList, error) {
		r, _ := t.roles.Get(p.ID)
		if err := t.roles.Delete(p.ID); err != nil {
			return proto.RoleList{}, err
		}
		record(ctx, "role_delete", r.Name)
		return roles(), nil
	}))
	srv.Handle("team.tree", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.TeamState, error) {
		return t.Tree(), nil
	}))
	srv.Handle("team.results", api.Func(func(_ context.Context, _ *api.Conn, p proto.IDParams) (proto.ResultList, error) {
		return t.Results(p.ID), nil
	}))
	srv.Handle("team.approveSpawn", api.Func(func(ctx context.Context, _ *api.Conn, p proto.ApproveSpawnParams) (proto.Empty, error) {
		if err := t.Approve(p.ID, p.Allow); err != nil {
			return proto.Empty{}, err
		}
		action := "spawn_refuse"
		if p.Allow {
			action = "spawn_allow"
		}
		record(ctx, action, p.ID)
		return proto.Empty{}, nil
	}))
}

// helperRepos is the repositories, as paths in the project folder, that a
// helper's new worktree is of: one, or for a worktree set two or more. named,
// when given, is them. A parent working in the project folder, when that
// holds several repositories rather than being one, gets the one holding the
// file it touched last; with none touched it is asked to name them.
// Otherwise the worktree is of the parent's own checkout, and this is nil.
func helperRepos(project proto.Project, parent proto.Session, named []string) ([]string, error) {
	if len(named) == 0 {
		return touchedRepo(project, parent)
	}
	if len(named) > vcs.MaxSetRepos {
		return nil, fmt.Errorf("a worktree is made in at most %d repositories", vcs.MaxSetRepos)
	}
	var repos []string
	for _, n := range named {
		repo, err := files.CanonicalRepo(project.Root, n)
		if err != nil {
			return nil, fmt.Errorf("%q is not a repository of this project folder", n)
		}
		if !slices.Contains(repos, repo) {
			repos = append(repos, repo)
		}
	}
	return repos, nil
}

// touchedRepo is helperRepos when the parent names none.
func touchedRepo(project proto.Project, parent proto.Session) ([]string, error) {
	if !files.SameDir(parent.Checkout, project.Root) {
		return nil, nil
	}
	repos := files.Repos(project.Root)
	if len(repos) == 0 || repos[0].Path == "" {
		return nil, nil
	}
	// Newest first, and only those inside the folder: a part's place is
	// where its first path came.
	var touched []string
	for _, f := range slices.Backward(parent.FilesTouched) {
		if filepath.IsLocal(filepath.FromSlash(f)) {
			touched = append(touched, f)
		}
	}
	names := make([]string, len(repos))
	for i, r := range repos {
		names[i] = r.Path
	}
	// A clone the folder's repositories leave out, such as a package's in
	// node_modules, is not one.
	for _, p := range files.SplitByRepo(project.Root, touched) {
		if slices.Contains(names, p.Repo) {
			return []string{p.Repo}, nil
		}
	}
	return nil, fmt.Errorf("this project folder holds several repositories: name the ones for the worktree with repos, from %s", strings.Join(names, ", "))
}
