package claude

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/attach"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/internal/spawn"
	"github.com/jmwri/flockdeck/ide/internal/term"
	"github.com/jmwri/flockdeck/ide/internal/vcs"
	"github.com/jmwri/flockdeck/ide/proto"
)

const maxPrompt = 16 << 10

var permissionModes = []string{"default", "manual", "acceptEdits", "plan", "auto", "dontAsk", "bypassPermissions"}

// efforts are the values of --effort. Claude only warns about another one.
var efforts = []string{"low", "medium", "high", "xhigh", "max"}

// hookEvents are what the settings subscribe to.
var hookEvents = []string{
	"SessionStart", "UserPromptSubmit", "PreToolUse", "PermissionRequest", "Notification",
	"PostToolUse", "PostToolUseFailure", "PermissionDenied", "Stop", "StopFailure",
	"SubagentStart", "SubagentStop", "PreCompact", "PostCompact", "SessionEnd",
}

func (m *Manager) settingsPath(id string) string {
	return filepath.Join(m.o.StateDir, "sessions", id+".settings.json")
}

func (m *Manager) mcpPath(id string) string {
	return filepath.Join(m.o.StateDir, "sessions", id+".mcp.json")
}

func (m *Manager) removeSettings(id string) {
	_ = os.Remove(m.settingsPath(id))
	_ = os.Remove(m.mcpPath(id))
}

// dropLeftSettings removes the settings of sessions not in the list New read:
// a host that stopped before it saved a session it started left them. Each
// launch writes its own again, so none still in use goes.
func (m *Manager) dropLeftSettings() {
	dir := filepath.Dir(m.settingsPath("x"))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".settings.json")
		if !ok {
			id, ok = strings.CutSuffix(e.Name(), ".mcp.json")
		}
		if !ok || slices.ContainsFunc(m.sessions, func(s *session) bool { return s.ID == id }) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			m.o.Log.Printf("claude: removing a left session's settings: %v", err)
		}
	}
}

func (m *Manager) role(id string) (proto.AgentRole, bool) {
	if id == "" || m.o.Team == nil {
		return proto.AgentRole{}, false
	}
	return m.o.Team.Role(id)
}

// writeMCP writes the --mcp-config of a session that may start helpers. The
// tools use the token in the session's environment.
func (m *Manager) writeMCP(id string) error {
	b, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"flockdeck": map[string]any{
		"type": "stdio", "command": m.o.Self,
		"args": []string{"mcp", "--endpoint", strings.TrimSuffix(m.o.Endpoint, HookPath) + spawn.Path, "--session", id},
	}}})
	if err != nil {
		return err
	}
	return os.WriteFile(m.mcpPath(id), b, 0o600)
}

// writeSettings writes the file passed with --settings. Its hooks hold no
// secret: a command line can be read by other users, so the token is in the
// environment. env is the provider's, set there too so that the user's own
// settings cannot replace it; the file is the user's only, as the providers
// file is.
func (m *Manager) writeSettings(id string, cards, spawns bool, env map[string]string) error {
	type matcher struct {
		Hooks []hook `json:"hooks"`
	}
	hooks := map[string][]matcher{}
	posts := m.runsAtLeast(httpHooksVersion)
	for _, event := range hookEvents {
		var h hook
		switch {
		case cards && event == "PermissionRequest":
			// Held until a device answers, which only the command waits out.
			h = m.commandHook(id, "--hold")
			h.Timeout = int((holdFor + holdMargin) / time.Second)
		case posts:
			h = m.postHook(id)
		default:
			h = m.commandHook(id)
		}
		hooks[event] = []matcher{{Hooks: []hook{h}}}
	}
	// Stops Claude giving a device access to this machine by accident. It is
	// not a security boundary.
	permissions := map[string]any{"deny": []string{"Bash(flockdeck remote *)", "PowerShell(flockdeck remote *)"}}
	if spawns {
		// The host asks the user itself before it starts a helper.
		permissions["allow"] = []string{"mcp__flockdeck__spawn", "mcp__flockdeck__wait", "mcp__flockdeck__result"}
	}
	settings := map[string]any{"hooks": hooks, "permissions": permissions}
	if env != nil {
		settings["env"] = env
	}
	if m.o.Status != nil && m.o.Status.Enabled() {
		settings["statusLine"] = m.statusLineSetting(id)
	}
	b, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	path := m.settingsPath(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

// httpHooksVersion is the oldest Claude Code checked to post hook events
// itself (type "http", with headers from allowedEnvVars). An older one runs
// `flockdeck hook` for each event instead.
var httpHooksVersion = [3]int{2, 1, 345}

// hook is one hook of the settings file: a command, or a post to the host.
type hook struct {
	Type    string   `json:"type"`
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
	URL     string   `json:"url,omitempty"`
	// Headers take the token and launch from the environment, so neither
	// is written into the file.
	Headers        map[string]string `json:"headers,omitempty"`
	AllowedEnvVars []string          `json:"allowedEnvVars,omitempty"`
	Timeout        int               `json:"timeout"`
}

// commandHook runs `flockdeck hook`, which posts the event to the host.
func (m *Manager) commandHook(id string, extra ...string) hook {
	return hook{Type: "command", Command: m.o.Self, Timeout: 5,
		Args: append([]string{"hook", "--endpoint", m.o.Endpoint, "--session", id}, extra...)}
}

// postHook has Claude Code post the event to the host itself, as
// `flockdeck hook` would, without starting a process for each event. It
// waits for the answer, so events arrive in order and a prompt's answer can
// carry what helpers said.
func (m *Manager) postHook(id string) hook {
	return hook{Type: "http", URL: m.o.Endpoint + "?session=" + id, Timeout: 5,
		Headers:        map[string]string{"Authorization": "Bearer ${" + envToken + "}", api.LaunchHeader: "${" + envLaunch + "}"},
		AllowedEnvVars: []string{envToken, envLaunch}}
}

// launch is one command line of claude.
type launch struct {
	id     string
	resume string // conversation to resume, or empty for a new one
	fork   bool   // resume a copy, whose id is id
	model  string
	mode   string
	effort string
	prompt string
	images []string
	role   string
	on     onProvider
}

// args is the only builder of claude's arguments, so the preview shows what is
// run.
func (m *Manager) args(l launch) []string {
	var args []string
	switch {
	case l.resume != "" && l.fork:
		// The copy takes the session's id, so the host knows it from the start.
		args = append(args, "--resume", l.resume, "--fork-session", "--session-id", l.id)
	case l.resume != "":
		args = append(args, "--resume", l.resume)
	default:
		args = append(args, "--session-id", l.id)
	}
	args = append(args, "--settings", m.settingsPath(l.id))
	if l.model != "" {
		args = append(args, "--model", l.model)
	}
	if l.mode != "" {
		args = append(args, "--permission-mode", l.mode)
	}
	if l.effort != "" {
		args = append(args, "--effort", l.effort)
	}
	if role, ok := m.role(l.role); ok {
		if role.Briefing != "" {
			args = append(args, "--append-system-prompt", role.Briefing)
		}
		if role.MaySpawn {
			args = append(args, "--mcp-config", m.mcpPath(l.id))
		}
	}
	prompt := strings.TrimSpace(strings.Join(append([]string{l.prompt}, l.images...), "\n"))
	if prompt != "" {
		// After "--" a prompt starting with a dash is still a prompt.
		args = append(args, "--", prompt)
	}
	return args
}

// check refuses params that would not make the command line they seem to.
func (m *Manager) check(p proto.SessionStartParams) error {
	if !provider.ValidModel(p.Model) {
		return api.Errorf(proto.CodeInvalid, "that is not a model name")
	}
	if p.PermissionMode != "" && !slices.Contains(permissionModes, p.PermissionMode) {
		return api.Errorf(proto.CodeInvalid, "that is not a permission mode")
	}
	if p.Effort != "" && !slices.Contains(efforts, p.Effort) {
		return api.Errorf(proto.CodeInvalid, "that is not an effort level")
	}
	if len(p.Prompt) > maxPrompt {
		return api.Errorf(proto.CodeInvalid, "the prompt is over %d KB", maxPrompt>>10)
	}
	if strings.ContainsRune(p.Prompt, 0) {
		return api.Errorf(proto.CodeInvalid, "the prompt holds a NUL character")
	}
	if p.Name != "" && p.Name != shorten(p.Name) {
		return api.Errorf(proto.CodeInvalid, "a name is 1 to %d characters on one line", maxName)
	}
	if len(p.Images) > 0 {
		target, err := m.o.Projects.Checkout(p.CheckoutParams)
		if err != nil {
			return err
		}
		for _, image := range p.Images {
			if !m.isAttachment(p.ProjectID, target, image) {
				return api.Errorf(proto.CodeInvalid, "attach images before starting")
			}
		}
	}
	return nil
}

// quote makes an argument readable as one in the preview. The command is never
// run through a shell.
func quote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\r\n\"'&|<>()$`;*?") {
		return s
	}
	return strconv.Quote(s)
}

// Preview is the command Start would run. The session's id is chosen at start,
// so it is shown as "<new>".
func (m *Manager) Preview(p proto.SessionStartParams) (proto.SessionPreview, error) {
	p, err := m.prepare(p)
	if err != nil {
		return proto.SessionPreview{}, err
	}
	l := launch{id: "<new>", role: p.RoleID, model: p.Model, mode: p.PermissionMode, effort: p.Effort, prompt: p.Prompt, images: p.Images}
	var res proto.SessionPreview
	// What Start would refuse for the Claude Code found, said before it is
	// asked to. Its version is looked up once and then kept.
	_, err = m.program(context.Background())
	if err == nil {
		err = m.optionsSupported(l)
	}
	var coded *proto.Error
	if errors.As(err, &coded) {
		res.Note = coded.Message
	}
	words := []string{"claude"}
	for _, a := range m.args(l) {
		if m.goos == "windows" && filepath.IsAbs(a) && !strings.ContainsAny(a, " \n\"") {
			words = append(words, a) // quoting would double every backslash
			continue
		}
		words = append(words, quote(a))
	}
	res.Command = strings.Join(words, " ")
	return res, nil
}

// prepare fills in the provider and model as a start does, from the
// session's choice, the role's and the project's, and checks the params.
// Start and Preview share it, so that the preview shows what runs.
func (m *Manager) prepare(p proto.SessionStartParams) (proto.SessionStartParams, error) {
	role, known := m.role(p.RoleID)
	if p.RoleID != "" && !known {
		return p, api.Errorf(proto.CodeInvalid, "there is no such role")
	}
	on, model, err := provider.Choose(m.findProvider,
		provider.Choice{Provider: p.Provider, Model: p.Model},
		provider.Choice{Provider: role.Provider, Model: role.Model},
		m.projectChoice(p.ProjectID))
	if err != nil {
		return p, err
	}
	p.Provider, p.Model = on.ID, model
	return p, m.check(p)
}

// CheckModel refuses what could not be passed as --model.
func (m *Manager) CheckModel(model string) error {
	return m.check(proto.SessionStartParams{Model: model})
}

// run starts claude for s in a terminal. The caller holds m.mu, so that no
// hook of the new process is read before s says which launch it is.
func (m *Manager) run(s *session, exe string, l launch, cols, rows int) error {
	if err := m.optionsSupported(l); err != nil {
		return err
	}
	cards := m.offersCards()
	role, _ := m.role(s.RoleID)
	l.role = s.RoleID
	if err := m.writeSettings(s.ID, cards, role.MaySpawn, l.on.settingsEnv(l.model)); err != nil {
		return err
	}
	if role.MaySpawn {
		if err := m.writeMCP(s.ID); err != nil {
			return err
		}
	}
	launchID := id.New(8)
	var keys []string
	if m.o.Keys != nil {
		keys = m.o.Keys(s.ProjectID)
	}
	env := launchEnv(m.goos, os.Environ(), keys, l.on.env(l.model), !l.on.p.IsDefault(),
		envToken+"="+m.hookToken, envLaunch+"="+launchID)
	t, err := m.o.Terminals.Start(term.Spec{
		Dir:  s.Checkout,
		Argv: append([]string{exe}, m.args(l)...),
		Env:  env,
		Cols: cols, Rows: rows, Title: s.Name, Owned: true,
	})
	if err != nil {
		m.o.Log.Printf("claude: start: %v", err)
		return &proto.Error{Code: proto.CodeClaude, Message: "Claude could not be started", Detail: err.Error()}
	}
	s.term, s.TermID, s.PID, s.LaunchID = t, t.ID(), t.PID(), launchID
	s.alive(m.clock())
	s.held = l.on
	s.keyed = keyedLaunch(env, m.goos)
	s.Mode = l.mode // until the launch says otherwise
	s.begun = make(chan struct{})
	s.ExitCode, s.Tool, s.Background = nil, "", 0
	s.agents, s.shells, s.stopped = nil, 0, false
	s.cards, s.resume, s.cut, s.exitedAt = cards, false, false, time.Time{}
	s.Notice, s.launchNotice, s.screenLost = s.launchNotice, "", false
	m.closeRequests(s.ID, proto.OutcomeExpired)
	s.State, s.StateSince, s.WaitingFor = proto.StateStarting, now(), ""
	go m.watch(s, t)
	go m.watchScreen(s, launchID, t)
	return nil
}

// Start starts a new session. With NewBranch it first makes a worktree for it,
// or with Repos a worktree set, which is kept if claude then fails to start.
func (m *Manager) Start(ctx context.Context, p proto.SessionStartParams) (proto.Session, error) {
	return m.start(ctx, p, "")
}

// StartHelper starts a session another one asked for.
func (m *Manager) StartHelper(ctx context.Context, p proto.SessionStartParams, parentID string) (proto.Session, error) {
	return m.start(ctx, p, parentID)
}

func (m *Manager) start(ctx context.Context, p proto.SessionStartParams, parentID string) (proto.Session, error) {
	var none proto.Session
	p, err := m.prepare(p)
	if err != nil {
		return none, err
	}
	// A helper has no one to ask: the session that asked for it was.
	if parentID == "" && !p.StartAnyway {
		if err := m.roomFor(); err != nil {
			return none, err
		}
	}
	dir, err := m.o.Projects.Checkout(p.CheckoutParams)
	if err != nil {
		return none, err
	}
	exe, err := m.program(ctx)
	if err != nil {
		return none, err
	}
	// Before anything is made for the session, so that a server that is not
	// there refuses the start and leaves nothing behind.
	on, err := m.readyProvider(ctx, p.Provider, p.Model, againStart)
	if err != nil {
		return none, err
	}
	started := false
	defer func() {
		if !started {
			m.letGo(on)
		}
	}()
	// Uploads are read where the session runs: those of the project's own
	// checkout, the one asked for or the parent's are copied into a new
	// worktree.
	from := []string{dir}
	if home, err := m.home(p.ProjectID); err == nil {
		from = append(from, home)
	}
	if parent, ok := m.checkoutOf(parentID); ok {
		from = append(from, parent)
	}
	// A worktree set's worktree of each repository.
	var members []string
	switch {
	case len(p.Repos) > 0:
		if p.NewBranch == "" || p.Repo != "" || p.Checkout != "" {
			return none, api.Errorf(proto.CodeInvalid, "repos names the repositories of a new branch's worktree set, made from the project folder")
		}
		if dir, err = vcs.NewWorktreeSet(ctx, dir, p.Repos, p.NewBranch); err != nil {
			return none, err
		}
		// In the order of the repositories' paths, as a helper's are listed,
		// so that every view of the set names the same one first.
		for _, r := range slices.Sorted(slices.Values(p.Repos)) {
			members = append(members, vcs.SetMember(dir, r))
		}
	case p.NewBranch != "":
		if dir, err = vcs.NewWorktree(ctx, dir, p.NewBranch); err != nil {
			return none, err
		}
	}
	if p.Prompt, p.Images, err = attach.Carry(from, dir, p.Prompt, p.Images); err != nil {
		err = &proto.Error{Code: proto.CodeClaude, Message: "the attached images could not be copied to the session's folder", Detail: err.Error()}
		return none, keptWorktree(err, p.NewBranch, dir)
	}
	id := newID()
	s := &session{Session: proto.Session{
		ID: id, ConversationID: id, ProjectID: p.ProjectID, Checkout: dir,
		Model: p.Model, Provider: p.Provider, PermissionMode: p.PermissionMode, Effort: p.Effort, StartedBy: "user", FilesTouched: []string{},
		RoleID: p.RoleID, ParentID: parentID, Worktrees: members,
	}, prompt: p.Prompt, images: p.Images}
	if parentID != "" {
		s.StartedBy = "session"
	}
	for _, name := range []string{p.Name, shorten(p.Prompt), p.NewBranch} {
		if name != "" {
			s.Name, s.named = name, true
			break
		}
	}
	if !s.named {
		s.Name = "Claude"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	err = m.run(s, exe, launch{id: id, model: p.Model, mode: p.PermissionMode, effort: p.Effort, prompt: p.Prompt, images: p.Images, on: on}, p.Cols, p.Rows)
	if err != nil {
		m.removeSettings(id)
		return none, keptWorktree(err, p.NewBranch, dir)
	}
	started = true
	m.sessions = append(m.sessions, s)
	m.save()
	m.changed(s)
	return s.view(), nil
}

// keptWorktree adds to a start's error that the worktree made for its new
// branch, if there is one, was kept.
func keptWorktree(err error, branch, dir string) error {
	var e *proto.Error
	if branch != "" && errors.As(err, &e) {
		e.Detail += "\nThe worktree was kept at " + dir
	}
	return err
}

// checkoutOf is the checkout of a session, if there is one with that id.
func (m *Manager) checkoutOf(id string) (string, bool) {
	if id == "" {
		return "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.find(id)
	if err != nil {
		return "", false
	}
	return s.Checkout, true
}

// startedFresh is the notice of a session whose conversation Claude no longer
// stores, so that its launch began a new one.
const startedFresh = "The conversation was no longer stored, so this session started fresh."

// restart gives a claimed session a new process, resuming its conversation if
// claude has stored one.
// again is what a refusal the user can fix says to do once it is fixed.
func (m *Manager) restart(ctx context.Context, s *session, old Terminal, cols, rows int, again string) (proto.Session, error) {
	release := func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		s.busy = false
	}
	// Its folder may have been removed while it ran, by git worktree remove
	// or by hand. It is not started in one that is gone, which only says that
	// Claude could not be started.
	if !isDir(s.Checkout) {
		release()
		return proto.Session{}, api.Errorf(proto.CodeNotFound, "its folder is gone")
	}
	exe, err := m.program(ctx)
	if err != nil {
		release()
		return proto.Session{}, err
	}
	// The session was claimed, so its provider does not change meanwhile.
	// On the provider it holds already, the launch before ends first: a
	// server whose settings changed restarts only once nothing holds it.
	// On another, it runs on until that one is ready.
	m.mu.Lock()
	first := s.held.prepared && s.held.p.ID == s.Provider
	m.mu.Unlock()
	if first {
		m.endLaunch(s, old)
		old = nil
	}
	on, err := m.readyProvider(ctx, s.Provider, s.Model, again)
	if err != nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		s.busy = false
		if first {
			s.term, s.TermID, s.PID = nil, "", 0
			s.setState(proto.StateUnknown)
			m.changed(s)
		}
		return proto.Session{}, err
	}
	m.endLaunch(s, old)
	m.mu.Lock()
	defer m.mu.Unlock()
	defer func() { s.busy = false }()
	// In the mode it was last in, which the user may have changed since the
	// start: dropped from bypassPermissions, say.
	l := launch{id: s.ID, model: s.Model, mode: cmp.Or(s.Mode, s.PermissionMode), effort: s.Effort, on: on}
	switch {
	case transcriptPath(s.Checkout, s.ConversationID) != "":
		l.resume = s.ConversationID
	case s.ForkOf != "" && s.ConversationID == s.ID && transcriptPath(s.Checkout, s.ForkOf) != "":
		// A fork whose copy is not stored yet, as before anything was said in
		// it: copied again, or the restart would start an empty conversation.
		l.resume, l.fork = s.ForkOf, true
	case s.ConversationID != s.ID:
		// Nothing was said since /clear; start the session over.
		s.ConversationID = s.ID
		if transcriptPath(s.Checkout, s.ID) != "" {
			l.resume = s.ID
		}
	}
	if l.resume == "" {
		l.prompt, l.images = s.prompt, s.images
	}
	if err := m.run(s, exe, l, cols, rows); err != nil {
		m.letGo(on)
		s.term, s.TermID, s.PID = nil, "", 0
		s.setState(proto.StateUnknown)
		m.changed(s)
		return proto.Session{}, err
	}
	if l.resume == "" && !l.fork && s.said {
		s.Notice, s.said = startedFresh, false
	}
	m.save()
	m.changed(s)
	return s.view(), nil
}

// endLaunch closes a claimed session's process, if it has one, and lets go
// of the provider that launch held. Close returns once the process is gone,
// and so is what it was asking: watch skips a claimed session's end, and a
// new launch that fails to start would otherwise leave those requests open.
func (m *Manager) endLaunch(s *session, old Terminal) {
	if old != nil {
		_ = old.Close()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if old != nil {
		m.closeRequests(s.ID, proto.OutcomeExpired)
	}
	m.releaseHeld(s)
}

// fork starts a session on a copy of an earlier conversation. The copy's id is
// the session's, so a restart resumes the copy and not the original.
func (m *Manager) fork(ctx context.Context, p proto.SessionResumeParams) (proto.Session, error) {
	var none proto.Session
	if !p.StartAnyway {
		if err := m.roomFor(); err != nil {
			return none, err
		}
	}
	found, err := m.conversation(p.ProjectID, p.ConversationID)
	if err != nil {
		return none, err
	}
	exe, err := m.program(ctx)
	if err != nil {
		return none, err
	}
	id := newID()
	s := &session{named: true, Session: proto.Session{
		ID: id, ConversationID: id, ProjectID: p.ProjectID, ForkOf: p.ConversationID,
		Checkout: found.checkout, Name: shorten("Fork of " + found.title), StartedBy: "user", FilesTouched: []string{},
	}}
	if found.title == "" {
		s.Name = "Fork"
	}
	// The copy runs as the session it is a copy of, when one is open, on its
	// provider and in the mode that session is in now, and otherwise on the
	// project's provider, model and default mode, as a new session would.
	if s.Provider, s.Model, err = m.projectDefault(p.ProjectID); err != nil {
		return none, err
	}
	m.mu.Lock()
	for _, x := range m.sessions {
		if x.ConversationID == p.ConversationID && x.ProjectID == p.ProjectID {
			s.Model, s.Provider, s.Effort, s.PermissionMode = x.Model, x.Provider, x.Effort, x.PermissionMode
			if x.Mode != "" {
				s.PermissionMode = x.Mode
			}
		}
	}
	m.mu.Unlock()
	on, err := m.readyProvider(ctx, s.Provider, s.Model, againStart)
	if err != nil {
		return none, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.run(s, exe, launch{id: id, resume: p.ConversationID, fork: true, model: s.Model, mode: s.PermissionMode, effort: s.Effort, on: on}, p.Cols, p.Rows); err != nil {
		m.letGo(on)
		m.removeSettings(id)
		return none, err
	}
	m.sessions = append(m.sessions, s)
	m.save()
	m.changed(s)
	return s.view(), nil
}

// roomFor is nil when the computer has memory for another session's
// process, or the question to ask the user first.
func (m *Manager) roomFor() error {
	if m.o.Memory == nil {
		return nil
	}
	m.mu.Lock()
	var running []int
	for _, s := range m.sessions {
		if s.term != nil && s.PID != 0 && s.State != proto.StateExited {
			running = append(running, s.PID)
		}
	}
	m.mu.Unlock()
	return m.o.Memory.BeforeStart(running)
}

// Restart ends a session's process and starts it again.
func (m *Manager) Restart(ctx context.Context, id string) (proto.Session, error) {
	s, old, err := m.claim(id)
	if err != nil {
		return proto.Session{}, err
	}
	// The client resizes the terminal once it has attached.
	return m.restart(ctx, s, old, 0, 0, againStart)
}

// MoveTo starts a session again on another provider, resuming its
// conversation: on a local one when Anthropic has run out, and back on
// Anthropic once the limit resets. The model is the new provider's, as a
// session started there would have, since a model named for one provider
// means nothing to another. A session that leaves Anthropic while it has
// run out is marked as moved, so it can be offered the way back.
func (m *Manager) MoveTo(ctx context.Context, p proto.SessionMoveParams) (proto.Session, error) {
	to, err := m.findProvider(p.Provider)
	if err != nil {
		return proto.Session{}, err
	}
	if p.AfterTurn {
		if waiting, ok := m.moveAfterTurn(p.ID, to.ID); ok {
			return waiting, nil
		}
	}
	// A move starts Claude Code again, as a start does, so it asks the same
	// of a computer short of memory. The session's own process is counted,
	// though it ends first: what it frees is not known until it has.
	if !p.StartAnyway {
		if err := m.roomFor(); err != nil {
			return proto.Session{}, err
		}
	}
	s, old, err := m.claim(p.ID)
	if err != nil {
		return proto.Session{}, err
	}
	m.mu.Lock()
	was := s.Session
	role, _ := m.role(s.RoleID)
	_, model, err := provider.Choose(m.findProvider, provider.Choice{Provider: to.ID},
		provider.Choice{Provider: role.Provider, Model: role.Model}, m.projectChoice(s.ProjectID))
	if err != nil {
		s.busy = false
		m.mu.Unlock()
		return proto.Session{}, err
	}
	// Already running there, as a second window's move finds it once the
	// first's is done: starting it again would cut short what it began since.
	if old != nil && s.State != proto.StateLimited && s.Provider == to.ID && s.Model == model {
		s.busy = false
		if s.MovingTo != "" {
			s.MovingTo = ""
			m.save()
			m.changed(s)
		}
		v := s.view()
		m.mu.Unlock()
		return v, nil
	}
	ranOut := s.State == proto.StateLimited || m.o.Limits != nil && m.o.Limits.State().Limited
	switch {
	case to.IsDefault():
		s.MovedFrom = ""
	case provider.IsDefaultID(s.Provider) && ranOut:
		s.MovedFrom = provider.DefaultID
	}
	s.Provider, s.Model, s.Limit, s.MovingTo = to.ID, model, nil, ""
	// Its turn ends with the process, and the conversation resumed on the
	// other provider waits to be told to go on, so it says so. A move asked
	// with AfterTurn comes here only between turns.
	if old != nil && (s.State == proto.StateWorking || s.State == proto.StateWaiting) {
		s.launchNotice = movedNotice(to.Name)
	}
	m.mu.Unlock()
	moved, err := m.restart(ctx, s, old, 0, 0, againMove)
	if err != nil {
		m.mu.Lock()
		s.Provider, s.Model, s.MovedFrom, s.Limit, s.MovingTo = was.Provider, was.Model, was.MovedFrom, was.Limit, was.MovingTo
		s.launchNotice = ""
		m.changed(s)
		m.mu.Unlock()
	}
	return moved, err
}

// Resume opens an earlier conversation. One that already has a running session
// returns that session. With Fork it starts a new session on a copy instead.
func (m *Manager) Resume(ctx context.Context, p proto.SessionResumeParams) (proto.Session, error) {
	var none proto.Session
	if !validID(p.ConversationID) {
		return none, api.Errorf(proto.CodeInvalid, "that is not a conversation")
	}
	if p.Fork {
		return m.fork(ctx, p)
	}
	m.mu.Lock()
	var have *session
	for _, s := range m.sessions {
		if s.ConversationID == p.ConversationID && s.ProjectID == p.ProjectID {
			have = s
		}
	}
	if have != nil && have.term != nil && have.State != proto.StateExited {
		defer m.mu.Unlock()
		return have.view(), nil
	}
	m.mu.Unlock()
	if !p.StartAnyway {
		if err := m.roomFor(); err != nil {
			return none, err
		}
	}
	if have != nil {
		s, old, err := m.claim(have.ID)
		if err != nil {
			return none, err
		}
		return m.restart(ctx, s, old, p.Cols, p.Rows, againStart)
	}

	found, err := m.conversation(p.ProjectID, p.ConversationID)
	if err != nil {
		return none, err
	}
	exe, err := m.program(ctx)
	if err != nil {
		return none, err
	}
	s := &session{named: true, said: true, Session: proto.Session{
		ID: p.ConversationID, ConversationID: p.ConversationID, ProjectID: p.ProjectID,
		Checkout: found.checkout, Name: shorten(found.title), StartedBy: "user", FilesTouched: []string{},
	}}
	if s.Name == "" {
		s.Name = "Claude"
	}
	// On the project's provider and model, as a new session would be: without
	// --model a resumed conversation runs on Claude's default.
	if s.Provider, s.Model, err = m.projectDefault(p.ProjectID); err != nil {
		return none, err
	}
	on, err := m.readyProvider(ctx, s.Provider, s.Model, againStart)
	if err != nil {
		return none, err
	}
	started := false
	defer func() {
		if !started {
			m.letGo(on)
		}
	}()
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.ContainsFunc(m.sessions, func(x *session) bool {
		return x.ConversationID == p.ConversationID && x.ProjectID == p.ProjectID
	}) {
		return none, api.Errorf(proto.CodeConflict, "that conversation is already open in a session. Switch to it in Sessions.")
	}
	// The session that started this conversation and then cleared it keeps
	// its id while it holds another conversation.
	if _, err := m.find(s.ID); err == nil {
		s.ID = newID()
	}
	if err := m.run(s, exe, launch{id: s.ID, resume: p.ConversationID, model: s.Model, on: on}, p.Cols, p.Rows); err != nil {
		m.removeSettings(s.ID)
		return none, err
	}
	started = true
	m.sessions = append(m.sessions, s)
	m.save()
	m.changed(s)
	return s.view(), nil
}
