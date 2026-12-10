package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/spawn"
	"github.com/jmwri/flockdeck/ide/internal/term"
	"github.com/jmwri/flockdeck/ide/internal/vcs"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

const maxPrompt = 16 << 10

// minVersion is the oldest Claude Code whose hooks give the status. It is also
// the first that starts a hook as a program and arguments, with no shell.
var minVersion = [3]int{2, 1, 269}

var permissionModes = []string{"default", "manual", "acceptEdits", "plan", "auto", "dontAsk", "bypassPermissions"}

// efforts are the values of --effort. Claude only warns about another one.
var efforts = []string{"low", "medium", "high", "xhigh", "max"}

// optionsVersion is the Claude Code --effort and a fork (--resume with
// --fork-session and --session-id) were checked with. An older one may not
// have them, so they are refused before it is run.
var optionsVersion = [3]int{2, 1, 341}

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
// environment.
func (m *Manager) writeSettings(id, dir string, cards, spawns bool) error {
	type hook struct {
		Type    string   `json:"type"`
		Command string   `json:"command"`
		Args    []string `json:"args"`
		Timeout int      `json:"timeout"`
	}
	type matcher struct {
		Hooks []hook `json:"hooks"`
	}
	hooks := map[string][]matcher{}
	for _, event := range hookEvents {
		h := hook{
			Type: "command", Command: m.o.Self, Timeout: 5,
			Args: []string{"hook", "--endpoint", m.o.Endpoint, "--session", id},
		}
		if cards && event == "PermissionRequest" {
			h.Timeout = int((holdFor + holdMargin) / time.Second)
			h.Args = append(h.Args, "--hold")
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
	if m.o.Status != nil && m.o.Status.Enabled() {
		settings["statusLine"] = m.statusLineSetting(id, dir)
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

// launch is one command line of claude.
type launch struct {
	id      string
	project string
	resume  string // conversation to resume, or empty for a new one
	fork    bool   // resume a copy, whose id is id
	model   string
	mode    string
	effort  string
	prompt  string
	images  []string
	role    string
}

// args is the only builder of claude's arguments, so the preview shows what is
// run.
func (m *Manager) args(l launch) []string {
	var args []string
	// Claude may read the project's uploads without asking, including those
	// attached after the start or a restart, and no other project's.
	dirs := []string{m.projectAttachments(l.project)}
	for _, image := range l.images {
		// One from before there were folders per project.
		if dir := filepath.Dir(image); !slices.Contains(dirs, dir) && filepath.Dir(dir) == m.attachments() {
			dirs = append(dirs, dir)
		}
	}
	if validID(l.project) {
		for _, dir := range dirs {
			args = append(args, "--add-dir", dir)
		}
	}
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
	if !spawn.ValidModel(p.Model) {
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
	for _, image := range p.Images {
		if !m.isAttachment(p.ProjectID, image) {
			return api.Errorf(proto.CodeInvalid, "attach images before starting")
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
	l := launch{id: "<new>", project: p.ProjectID, role: p.RoleID, model: p.Model, mode: p.PermissionMode, effort: p.Effort, prompt: p.Prompt, images: p.Images}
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

type versionCache struct {
	sync.Mutex
	exe     string
	stamp   string // the size and modification time of exe when it was read
	version string
	// read runs `exe --version`; tests replace it.
	read func(ctx context.Context, exe string) (string, error)
}

// stampOf changes when the program at exe is replaced, as `claude update`
// does in place.
func stampOf(exe string) string {
	fi, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d %d", fi.Size(), fi.ModTime().UnixNano())
}

func readVersion(ctx context.Context, exe string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--version")
	cmd.Env = append(os.Environ(), sysproc.NoCwdSearch)
	sysproc.NoWindow(cmd)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// program finds claude and refuses one too old to report its state.
func (m *Manager) program(ctx context.Context) (string, error) {
	name := m.o.Program
	if name == "" {
		name = "claude"
	}
	exe, err := exec.LookPath(name)
	if err != nil {
		return "", api.Errorf(proto.CodeClaude, "Claude Code was not found on PATH")
	}
	m.version.Lock()
	defer m.version.Unlock()
	stamp := stampOf(exe)
	if m.version.exe == exe && m.version.stamp == stamp && atLeast(m.version.version, minVersion) {
		return exe, nil
	}
	read := m.version.read
	if read == nil {
		read = readVersion
	}
	version, err := read(ctx, exe)
	if version == "" {
		m.o.Log.Printf("claude: --version: %v", err)
		return "", api.Errorf(proto.CodeClaude, "could not read Claude Code's version")
	}
	if !atLeast(version, minVersion) {
		return "", api.Errorf(proto.CodeClaude, "Claude Code %s is too old; %d.%d.%d or later is needed",
			shorten(version), minVersion[0], minVersion[1], minVersion[2])
	}
	m.version.exe, m.version.stamp, m.version.version = exe, stamp, version
	return exe, nil
}

// atLeast reads a version as `claude --version` prints it.
func atLeast(version string, min [3]int) bool {
	field, _, _ := strings.Cut(version, " ")
	parts := strings.SplitN(field, ".", 3)
	if len(parts) != 3 {
		return false
	}
	var got [3]int
	for i, part := range parts {
		if end := strings.IndexFunc(part, func(r rune) bool { return r < '0' || r > '9' }); end >= 0 {
			part = part[:end]
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return false
		}
		got[i] = n
	}
	return slices.Compare(got[:], min[:]) >= 0
}

// markers say the host itself was started inside a Claude Code session, which
// a new one must not believe about itself, nor be handed that session's
// messaging socket and token. Settings the user may have set for sign-in or
// configuration (ANTHROPIC_*, CLAUDE_CONFIG_DIR and the like) are kept.
var markers = []string{
	"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_SESSION_ID", "CLAUDE_CODE_CHILD_SESSION",
	"CLAUDE_CODE_SSE_PORT", "CLAUDE_CODE_SESSION_ACCESS_TOKEN",
	"CLAUDE_CODE_MESSAGING_SOCKET", "CLAUDE_CODE_MESSAGING_TOKEN", "CLAUDE_PID",
	"CLAUDE_CODE_CHILD_NOTES_DIR", "CLAUDE_CODE_SESSION_ATTENDED",
	"CLAUDE_CODE_STARTER_READS_FOLDER_SETTINGS", "CLAUDE_CODE_EXECPATH",
	"CLAUDE_EFFORT", "AI_AGENT", envToken, envLaunch,
}

func environment(base []string, goos string, extra ...string) []string {
	strip := markers
	if goos != "windows" {
		strip = append(slices.Clip(strip), "TERM", "TERM_PROGRAM", "TERM_PROGRAM_VERSION", "TMUX", "TMUX_PANE", "STY")
		extra = append(extra, "TERM=xterm-256color", "COLORTERM=truecolor")
	}
	var env []string
	for _, kv := range base {
		name, _, _ := strings.Cut(kv, "=")
		if goos == "windows" {
			name = strings.ToUpper(name)
		}
		if !slices.Contains(strip, name) {
			env = append(env, kv)
		}
	}
	return append(env, extra...)
}

// override sets variables in env, taking out what they replace.
func override(env []string, goos string, set []string) []string {
	key := func(kv string) string {
		name, _, _ := strings.Cut(kv, "=")
		if goos == "windows" {
			name = strings.ToUpper(name)
		}
		return name
	}
	env = slices.DeleteFunc(env, func(kv string) bool {
		return slices.ContainsFunc(set, func(s string) bool { return key(s) == key(kv) })
	})
	return append(env, set...)
}

// withModel fills in the project's default model.
func (m *Manager) withModel(p proto.SessionStartParams) proto.SessionStartParams {
	if p.Model == "" {
		if project, err := m.o.Projects.Get(p.ProjectID); err == nil {
			p.Model = project.Model
		}
	}
	return p
}

// prepare fills in the model as a start does, the role's before the
// project's, and checks the params. Start and Preview share it, so that the
// preview shows what runs.
func (m *Manager) prepare(p proto.SessionStartParams) (proto.SessionStartParams, error) {
	role, known := m.role(p.RoleID)
	if p.RoleID != "" && !known {
		return p, api.Errorf(proto.CodeInvalid, "there is no such role")
	}
	if p.Model == "" {
		p.Model = role.Model
	}
	p = m.withModel(p)
	return p, m.check(p)
}

// CheckModel refuses what could not be passed as --model.
func (m *Manager) CheckModel(model string) error {
	return m.check(proto.SessionStartParams{Model: model})
}

// optionsSupported refuses an option the Claude Code found is too old for.
// It reads the version program found last.
func (m *Manager) optionsSupported(l launch) error {
	if l.effort == "" && !l.fork {
		return nil
	}
	m.version.Lock()
	ok := atLeast(m.version.version, optionsVersion)
	m.version.Unlock()
	if ok {
		return nil
	}
	what := "An effort level"
	if l.fork {
		what = "Forking a conversation"
	}
	return api.Errorf(proto.CodeClaude, "%s needs Claude Code %d.%d.%d or later. Update it with `claude update`.",
		what, optionsVersion[0], optionsVersion[1], optionsVersion[2])
}

// run starts claude for s in a terminal. The caller holds m.mu, so that no
// hook of the new process is read before s says which launch it is.
func (m *Manager) run(s *session, exe string, l launch, cols, rows int) error {
	if err := m.optionsSupported(l); err != nil {
		return err
	}
	cards := m.offersCards()
	role, _ := m.role(s.RoleID)
	l.role, l.project = s.RoleID, s.ProjectID
	if validID(s.ProjectID) {
		// --add-dir of a folder that is not there stops claude.
		if err := os.MkdirAll(m.projectAttachments(s.ProjectID), 0o700); err != nil {
			return err
		}
	}
	if err := m.writeSettings(s.ID, s.Checkout, cards, role.MaySpawn); err != nil {
		return err
	}
	if role.MaySpawn {
		if err := m.writeMCP(s.ID); err != nil {
			return err
		}
	}
	launchID := id.New(8)
	env := environment(os.Environ(), m.goos, envToken+"="+m.hookToken, envLaunch+"="+launchID)
	if m.o.Keys != nil {
		env = override(env, m.goos, m.o.Keys(s.ProjectID))
	}
	t, err := m.o.Terminals.Start(term.Spec{
		Dir:  s.Checkout,
		Argv: append([]string{exe}, m.args(l)...),
		Env:  env,
		Cols: cols, Rows: rows, Title: s.Name,
	})
	if err != nil {
		m.o.Log.Printf("claude: start: %v", err)
		return &proto.Error{Code: proto.CodeClaude, Message: "Claude could not be started", Detail: err.Error()}
	}
	s.term, s.TermID, s.PID, s.LaunchID = t, t.ID(), t.PID(), launchID
	s.Mode = "" // what the new launch is in is not known until it says
	s.ExitCode, s.Tool, s.Background = nil, "", 0
	s.agents, s.shells, s.stopped = nil, 0, false
	s.cards = cards
	m.closeRequests(s.ID, proto.OutcomeExpired)
	s.State, s.StateSince, s.WaitingFor = proto.StateStarting, now(), ""
	go m.watch(s, t)
	go m.watchScreen(s, launchID, t)
	return nil
}

// Start starts a new session. With NewBranch it first makes a worktree for it,
// which is kept if claude then fails to start.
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
	dir, err := m.o.Projects.Checkout(p.CheckoutParams)
	if err != nil {
		return none, err
	}
	exe, err := m.program(ctx)
	if err != nil {
		return none, err
	}
	if p.NewBranch != "" {
		if dir, err = vcs.NewWorktree(ctx, dir, p.NewBranch); err != nil {
			return none, err
		}
	}
	id := newID()
	s := &session{Session: proto.Session{
		ID: id, ConversationID: id, ProjectID: p.ProjectID, Checkout: dir,
		Model: p.Model, PermissionMode: p.PermissionMode, Effort: p.Effort, StartedBy: "user", FilesTouched: []string{},
		RoleID: p.RoleID, ParentID: parentID,
	}}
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
	err = m.run(s, exe, launch{id: id, model: p.Model, mode: p.PermissionMode, effort: p.Effort, prompt: p.Prompt, images: p.Images}, p.Cols, p.Rows)
	if err != nil {
		m.removeSettings(id)
		if p.NewBranch != "" {
			var e *proto.Error
			if errors.As(err, &e) {
				e.Detail += "\nThe worktree was kept at " + dir
			}
		}
		return none, err
	}
	m.sessions = append(m.sessions, s)
	m.save()
	m.changed(s)
	return s.view(), nil
}

// restart gives a claimed session a new process, resuming its conversation if
// claude has stored one.
func (m *Manager) restart(ctx context.Context, s *session, old Terminal, cols, rows int) (proto.Session, error) {
	release := func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		s.busy = false
	}
	exe, err := m.program(ctx)
	if err != nil {
		release()
		return proto.Session{}, err
	}
	if old != nil {
		_ = old.Close()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	defer func() { s.busy = false }()
	l := launch{id: s.ID, model: s.Model, mode: s.PermissionMode, effort: s.Effort}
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
	if err := m.run(s, exe, l, cols, rows); err != nil {
		s.term, s.TermID, s.PID = nil, "", 0
		s.setState(proto.StateUnknown)
		m.changed(s)
		return proto.Session{}, err
	}
	m.save()
	m.changed(s)
	return s.view(), nil
}

// fork starts a session on a copy of an earlier conversation. The copy's id is
// the session's, so a restart resumes the copy and not the original.
func (m *Manager) fork(ctx context.Context, p proto.SessionResumeParams) (proto.Session, error) {
	var none proto.Session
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
	// The copy runs as the session it is a copy of, when one is open, in the
	// mode that session is in now, and otherwise on the project's model and
	// default mode, as a new session would.
	s.Model = m.withModel(proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: p.ProjectID}}).Model
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.sessions {
		if x.ConversationID == p.ConversationID && x.ProjectID == p.ProjectID {
			s.Model, s.Effort, s.PermissionMode = x.Model, x.Effort, x.PermissionMode
			if x.Mode != "" {
				s.PermissionMode = x.Mode
			}
		}
	}
	if err := m.run(s, exe, launch{id: id, resume: p.ConversationID, fork: true, model: s.Model, mode: s.PermissionMode, effort: s.Effort}, p.Cols, p.Rows); err != nil {
		m.removeSettings(id)
		return none, err
	}
	m.sessions = append(m.sessions, s)
	m.save()
	m.changed(s)
	return s.view(), nil
}

// Restart ends a session's process and starts it again.
func (m *Manager) Restart(ctx context.Context, id string) (proto.Session, error) {
	s, old, err := m.claim(id)
	if err != nil {
		return proto.Session{}, err
	}
	// The client resizes the terminal once it has attached.
	return m.restart(ctx, s, old, 0, 0)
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
	if have != nil {
		s, old, err := m.claim(have.ID)
		if err != nil {
			return none, err
		}
		return m.restart(ctx, s, old, p.Cols, p.Rows)
	}

	found, err := m.conversation(p.ProjectID, p.ConversationID)
	if err != nil {
		return none, err
	}
	exe, err := m.program(ctx)
	if err != nil {
		return none, err
	}
	s := &session{named: true, Session: proto.Session{
		ID: p.ConversationID, ConversationID: p.ConversationID, ProjectID: p.ProjectID,
		Checkout: found.checkout, Name: shorten(found.title), StartedBy: "user", FilesTouched: []string{},
	}}
	if s.Name == "" {
		s.Name = "Claude"
	}
	// On the project's model, as a new session would be: without --model a
	// resumed conversation runs on Claude's default.
	s.Model = m.withModel(proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: p.ProjectID}}).Model
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.ContainsFunc(m.sessions, func(x *session) bool {
		return x.ConversationID == p.ConversationID && x.ProjectID == p.ProjectID
	}) {
		return none, api.Errorf(proto.CodeConflict, "that conversation is already open")
	}
	// The session that started this conversation and then cleared it keeps
	// its id while it holds another conversation.
	if _, err := m.find(s.ID); err == nil {
		s.ID = newID()
	}
	if err := m.run(s, exe, launch{id: s.ID, resume: p.ConversationID, model: s.Model}, p.Cols, p.Rows); err != nil {
		m.removeSettings(s.ID)
		return none, err
	}
	m.sessions = append(m.sessions, s)
	m.save()
	m.changed(s)
	return s.view(), nil
}
