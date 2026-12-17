package proto

// Project is a folder opened in the IDE.
type Project struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Root     string `json:"root"` // absolute
	OpenedAt string `json:"openedAt"`
	// Model is what this project's sessions start with when none is chosen.
	Model string `json:"model,omitempty"`
	// Provider is the id of the provider this project's sessions start on
	// when neither the session nor its role names one; empty is Anthropic.
	Provider string `json:"provider,omitempty"`
	// SpawnUnasked lets this project's sessions start helpers without asking.
	SpawnUnasked bool `json:"spawnUnasked,omitempty"`
	// PullMode is how a pull brings in a branch that has moved on as well as
	// fallen behind, once chosen; none asks.
	PullMode PullMode `json:"pullMode,omitempty"`
	// FormatOnSave has the window reformat a changed file through its
	// language server before saving it.
	FormatOnSave bool `json:"formatOnSave,omitempty"`
	// RerunOnSave has the window run the latest tests again once a file of
	// the project is saved.
	RerunOnSave bool `json:"rerunOnSave,omitempty"`
}

// Checkout is a working tree of a project. It is read from git, never stored.
type Checkout struct {
	Path      string `json:"path"`
	Branch    string `json:"branch"` // empty when HEAD is detached
	ProjectID string `json:"projectId"`
	Dirty     bool   `json:"dirty"`
	Ahead     int    `json:"ahead"`
	Behind    int    `json:"behind"`
	// NewBranch is a branch with no upstream that a push would publish, to
	// its remote under the same name, setting the upstream. Ahead is then its
	// commits that remote does not have.
	NewBranch bool `json:"newBranch,omitempty"`
}

// SessionState is what a Claude session is doing. It is "unknown" after a host
// restart until a hook says otherwise.
type SessionState string

// Session states. "exited" comes with Session.ExitCode.
const (
	StateStarting SessionState = "starting"
	StateWorking  SessionState = "working"
	StateWaiting  SessionState = "waiting"
	StateIdle     SessionState = "idle"
	StateFinished SessionState = "finished"
	StateUnknown  SessionState = "unknown"
	StateExited   SessionState = "exited"
	// StateLimited is a session on Anthropic whose turn ended on a rate,
	// usage or billing limit. Limit says which and when it resets.
	StateLimited SessionState = "limited"
)

// WaitKind is what a waiting session waits for, and the kind of a pending
// request.
type WaitKind string

// Kinds of waiting.
const (
	WaitPermission WaitKind = "permission"
	WaitQuestion   WaitKind = "question"
	WaitPlan       WaitKind = "plan"
	// WaitSpawn is a session whose helper the user is asked to start.
	WaitSpawn WaitKind = "spawn"
	// WaitStartup is a session whose pane shows a question Claude asks
	// before it starts, whether to trust the folder say.
	WaitStartup WaitKind = "startup"
)

// FileWrite is a file a session changed and when it last did.
type FileWrite struct {
	// Path is relative to the session's checkout when inside it, with
	// forward slashes, as in FilesTouched.
	Path string `json:"path"`
	At   string `json:"at"` // RFC 3339
}

// MaxWrites is how many of a session's latest writes it carries.
const MaxWrites = 20

// Session is one Claude Code conversation the host runs.
type Session struct {
	ID             string `json:"id"` // also Claude's --session-id
	ConversationID string `json:"conversationId"`
	ProjectID      string `json:"projectId"`
	Checkout       string `json:"checkout"` // path of the working tree
	Name           string `json:"name"`
	RoleID         string `json:"roleId,omitempty"`
	Model          string `json:"model,omitempty"`
	// Provider is the id of the provider the session runs on. Sessions
	// started before providers existed have none, which is Anthropic.
	Provider       string `json:"provider,omitempty"`
	PermissionMode string `json:"permissionMode,omitempty"`
	Effort         string `json:"effort,omitempty"` // --effort it was started with
	// ForkOf is the conversation a fork was copied from, for as long as
	// the copy may not be stored yet.
	ForkOf     string       `json:"forkOf,omitempty"`
	ParentID   string       `json:"parentId,omitempty"`
	State      SessionState `json:"state"`
	WaitingFor WaitKind     `json:"waitingFor,omitempty"`
	ExitCode   *int         `json:"exitCode,omitempty"`
	StateSince string       `json:"stateSince"`
	Tool       string       `json:"tool,omitempty"`
	Background int          `json:"background"`
	StartedBy  string       `json:"startedBy"`
	LaunchID   string       `json:"launchId"`
	PID        int          `json:"pid,omitempty"`
	TermID     string       `json:"termId,omitempty"` // terminal the CLI runs in
	// FilesTouched is from hook events. It only grows, so session.changed
	// leaves it out while it is as it was in the last one.
	FilesTouched []string `json:"filesTouched,omitempty"`
	// Writes are the files it changed most recently, newest first, each
	// with when it last did, so a commit can name a session that wrote a
	// file it takes. Bounded by MaxWrites. Since minor 10.
	Writes []FileWrite `json:"writes,omitempty"`
	// Mode is the permission mode the session is in now, as its last hook
	// said; PermissionMode is the one it was started with.
	Mode string `json:"mode,omitempty"`
	// Pinned sessions are listed before the others.
	Pinned bool `json:"pinned,omitempty"`
	// Queued is the prompt the host types into the session once Claude
	// waits at its prompt.
	Queued string `json:"queued,omitempty"`
	// Worktrees are the worktrees of a session started in a worktree set,
	// one per repository in the order of their paths; Checkout is the
	// set's folder. Each is reviewed and merged on its own.
	Worktrees []string `json:"worktrees,omitempty"`
	// Notice says in a sentence why the host did not start the session again
	// when it started, why its last launch began a new conversation, or that
	// the host started it again after its Claude Code ended unexpectedly.
	Notice string `json:"notice,omitempty"`
	// Resuming says the host is about to start the session again, resuming
	// its conversation, as it does with each session that was running when
	// the last host stopped.
	Resuming bool `json:"resuming,omitempty"`
	// Limit is the limit a limited session ran into.
	Limit *SessionLimit `json:"limit,omitempty"`
	// MovedFrom is the provider a session left when it ran out, Anthropic,
	// so it can be moved back once the limit resets.
	MovedFrom string `json:"movedFrom,omitempty"`
	// MovingTo is the provider a session moves to once its turn ends, which a
	// move asked with AfterTurn waits for. From minor 24.
	MovingTo string `json:"movingTo,omitempty"`
	// StuckSince is when the host marked a working session as maybe stuck:
	// for some minutes it wrote nothing to its terminal, sent no hook event
	// and its processes used no CPU. Empty while it is not marked. The mark
	// goes as soon as any of those happens; the host never acts on it.
	StuckSince string `json:"stuckSince,omitempty"`
	// StuckLong says it has been marked for ten minutes, when a phone that
	// asks to hear of sessions that wait is told.
	StuckLong bool `json:"stuckLong,omitempty"`
}

// LimitReason is what ran out.
type LimitReason string

// Limit reasons.
const (
	// LimitRate is a rate or usage limit a turn ran into.
	LimitRate LimitReason = "rate_limit"
	// LimitBilling is the account's credit or billing.
	LimitBilling LimitReason = "billing"
	// LimitUsage is a usage window the status line reported at 100%.
	LimitUsage LimitReason = "usage"
)

// SessionLimit is the limit a session's turn ended on. ResetsAt is in Unix
// seconds, zero when not known.
type SessionLimit struct {
	Reason   LimitReason `json:"reason"`
	ResetsAt int64       `json:"resetsAt,omitempty"`
}

// Limits says whether the host's Anthropic sign-in has run out: answers
// limits.get and travels with limits.changed. ResetsAt is in Unix seconds,
// zero when not known.
type Limits struct {
	Limited  bool        `json:"limited"`
	Reason   LimitReason `json:"reason,omitempty"`
	ResetsAt int64       `json:"resetsAt,omitempty"`
}

// Outcome is what became of a pending request.
type Outcome string

// Outcomes. Nothing is "confirmed" until Claude reports the tool ran.
const (
	OutcomeOpen           Outcome = "open"
	OutcomeSent           Outcome = "sent"
	OutcomeConfirmed      Outcome = "confirmed"
	OutcomeDeniedSent     Outcome = "deniedSent"
	OutcomeAnsweredAtDesk Outcome = "answeredAtDesk"
	// OutcomeExpired is a request whose session ended or was restarted.
	OutcomeExpired Outcome = "expired"
	// OutcomeTimedOut is a request no device answered in the time the host
	// holds it. The hook printed nothing, so Claude still asks in the terminal.
	OutcomeTimedOut Outcome = "timedOut"
	OutcomeUnused   Outcome = "unused"
	// OutcomeUnknown is a request whose fate Claude did not say.
	OutcomeUnknown Outcome = "unknown"
)

// PendingRequest is a question Claude is waiting on. It lives in memory only.
type PendingRequest struct {
	ID        string         `json:"id"`
	SessionID string         `json:"sessionId"`
	Kind      WaitKind       `json:"kind"`
	ToolName  string         `json:"toolName"`
	ToolInput map[string]any `json:"toolInput"`
	// Truncated means ToolInput is not all of it: only the terminal, or a
	// refusal, can answer.
	Truncated bool    `json:"truncated,omitempty"`
	OpenedAt  string  `json:"openedAt"`
	Outcome   Outcome `json:"outcome"`
}

// Decision is a device's answer to a pending request.
type Decision string

// Decisions. Allow is for a permission, choice and dismiss for a question,
// approvePlan for a plan; deny refuses any of them.
const (
	DecisionAllow       Decision = "allow"
	DecisionDeny        Decision = "deny"
	DecisionChoice      Decision = "choice"
	DecisionApprovePlan Decision = "approvePlan"
	DecisionDismiss     Decision = "dismiss"
)

// RequestList answers requests.list: the open requests and recently closed
// ones, oldest first.
type RequestList struct {
	Requests []PendingRequest `json:"requests"`
}

// RequestAnswerParams answers one request.
type RequestAnswerParams struct {
	ID       string   `json:"id"`
	Decision Decision `json:"decision"`
	Reason   string   `json:"reason,omitempty"` // with deny and dismiss
	Choice   string   `json:"choice,omitempty"` // the label picked, with choice
	// Typed: Choice is the person's own answer, as the question's Other
	// takes in the terminal, rather than one of the labels.
	Typed bool `json:"typed,omitempty"`
	// Answers, with choice in place of Choice, answers every question of a
	// question request at once, by its text: one of its labels or the
	// person's own words, or for a multi-select its labels joined by ", ".
	Answers map[string]string `json:"answers,omitempty"`
}

// Result is what a finished helper session returns to the one that started it.
type Result struct {
	SessionID    string   `json:"sessionId"`
	FinalMessage string   `json:"finalMessage"`
	Branch       string   `json:"branch"`
	Commits      []string `json:"commits"`
	Files        []string `json:"files"`
	FinishedAt   string   `json:"finishedAt"`
	ReadByParent bool     `json:"readByParent"`
}

// AgentRole is a team role. (Role is a connection's access level.)
type AgentRole struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Model    string `json:"model,omitempty"`
	Provider string `json:"provider,omitempty"` // a provider id; empty leaves it to the project
	MaySpawn bool   `json:"maySpawn"`
	Briefing string `json:"briefing"`
}

// CheckRun is one run of a project's check command against a commit.
type CheckRun struct {
	ProjectID string `json:"projectId"`
	Commit    string `json:"commit"`
	Name      string `json:"name"`
	Command   string `json:"command"`
	Exit      int    `json:"exit"`
	StartedAt string `json:"startedAt"`
	LogFile   string `json:"logFile"`
	Running   bool   `json:"running,omitempty"` // Exit means nothing yet
}

// Device is a paired device as clients see it. Its keys stay in the host.
type Device struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Role       Role   `json:"role"`
	VerifiedAt string `json:"verifiedAt,omitempty"`
	AddedBy    string `json:"addedBy"`
	LastSeen   string `json:"lastSeen,omitempty"`
	Pending    bool   `json:"pending,omitempty"` // waiting to be verified
	AddedAt    string `json:"addedAt"`
	ExpiresAt  string `json:"expiresAt,omitempty"` // while pending
	VerifiedBy string `json:"verifiedBy,omitempty"`
	Connected  bool   `json:"connected,omitempty"`
	// SafetyCode is eight groups of five digits, to compare again at any time.
	SafetyCode []string `json:"safetyCode"`
	// Fingerprint names both public keys; devices.verify takes it back.
	Fingerprint string `json:"fingerprint"`
	// NeedsCode is set for a device paired by email whose safety code has not
	// been compared: it is listed as added by email until it is confirmed
	// (devices.confirm) or made an Owner, both only at the computer, with the
	// fingerprint of the code compared.
	NeedsCode bool `json:"needsCode,omitempty"`
}

// DeviceNoticeEmail is the kind of notice of a device added by email.
const DeviceNoticeEmail = "email"

// DeviceNotice records a new pending device, a verified one or a role raise.
// Each client shows it until its user dismisses it there.
type DeviceNotice struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // pending, verified, role or DeviceNoticeEmail
	DeviceID string `json:"deviceId"`
	Device   string `json:"device"` // its name then
	By       string `json:"by"`     // "shell" or a device id
	At       string `json:"at"`
}

// AuditGroups are the actions the audit log records, by kind, in the order
// the audit log page offers them as filters. Every action the host writes is
// listed: a test reads each call that writes one.
var AuditGroups = []struct {
	Name    string
	Actions []string
}{
	{"devices", []string{"pair_link", "pair", "email_pairing", "verify", "confirm", "role", "revoke", "connect", "refused", "expire", "enable", "disable", "remote on", "remote off"}},
	{"account", []string{"billing link", "join code", "remove desktop", "delete account"}},
	{"flockdeck", []string{"update", "restart", "quit", "autostart_on", "autostart_off"}},
	{"git", []string{"merge", "checks_allow", "delete branch", "discard branch", "discard detached tree", "discard uncommitted work"}},
	{"keys and providers", []string{"key_set", "key_remove", "provider_set", "provider_remove", "provider_pull"}},
	{"roles and helpers", []string{"role_save", "role_delete", "spawn_ask", "spawn_unasked", "spawn_allow", "spawn_refuse"}},
	{"runs and debugging", []string{"run save", "run delete", "run start", "tests start", "tests start with coverage", "debug start", "debug stop", "debug set variable", "debug breakpoints"}},
}

// AuditActions are AuditGroups' actions, in order.
var AuditActions = func() []string {
	var all []string
	for _, g := range AuditGroups {
		all = append(all, g.Actions...)
	}
	return all
}()

// AuditEntry is one line of the audit log.
type AuditEntry struct {
	Time     string `json:"time"`
	DeviceID string `json:"deviceId"` // or "shell"
	Action   string `json:"action"`
	Target   string `json:"target"`
	Outcome  string `json:"outcome"`
	Count    int    `json:"count,omitempty"` // repeats counted into this line
}
