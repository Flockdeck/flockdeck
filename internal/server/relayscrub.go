package server

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/jmwri/flockdeck/internal/record"
	"github.com/jmwri/flockdeck/internal/session/transcript"
	"github.com/jmwri/flockdeck/internal/team"
)

// What goes to a window reached through the relay is scrubbed on its way out.
//
// Until the scrub task (X1) is done and reviewed, a window reached through the
// relay is sent no conversation text: not the words of the conversation, not a
// tool row, not the command or the question of a permission prompt, not the
// opening prompt, the live line or the last reply of a pane. It is sent the
// roster (names, status, activity, branch, counts) and the reason a pane needs
// the person, in words that carry none of that text. The terminal is a separate,
// sealed connection and is not covered here.
//
// So every message a control connection writes passes through
// controlClient.write, and when that connection is a relay one
// (controlClient.remote) the message is rewritten by the scrub registered for its
// type. The key is remote and not the device's role: a device with the full role
// gets the same scrub as a viewer. A window on this machine is never touched and
// is written the same bytes as before. The conversation commands are refused to
// a relay window as well (see refuseRemoteText), so these scrubs are the second
// lock and not the only one.
//
// A type with no scrub registered is dropped unless it is on relayPass, the list
// of types that carry nothing a pane made. A type that carries text must be
// registered, and TestRelayScrubCoversEveryCarrier fails when a new message
// holds a permission, a question or conversation text and is not.
//
// A scrub that cannot read its message drops it: the connection is never sent
// what could not be checked.

// detailsOnDesktop is the end of what a window reached through the relay is told
// of a permission prompt: what kind of thing it is, and that the rest is on the
// desktop. The same words are in the permission card's summary and in the
// agents list's waiting line, so a test can hold them together.
const detailsOnDesktop = "details on the desktop"

// relayScrubs is the registry: a message type to the function that makes it fit
// for the relay. A nil result drops the message.
var relayScrubs = map[string]func([]byte) []byte{
	"state":  scrubStateMsg,
	"agents": scrubAgentsMsg,
	// The conversation is for the desk until the scrub task is done. The page
	// is not dropped: it is the answer to conversationOpen, and a page that says
	// it is unsupported and holds nothing is how a phone is told to use the
	// terminal. Everything else about a conversation is dropped.
	"conversationPage": scrubConversationPage,
	// Notices and baton errors quote error strings: file names, ids, and text the
	// window itself sent. None quotes a pane's task or transcript (checked in T114),
	// but they are redacted and cut to a line so one that came to would not carry a page.
	"notice": scrubNotice,
	// The only teamResult a relay window is sent is the refusal of a team command.
	"teamResult": scrubTeamResult,
	// Likewise the only changesResult: the refusal of a command of the changes contract.
	"changesResult": scrubChangesResult,
	// Today a relay window is sent only the refusal of the command. The same message
	// carries the reason an answer could not be given, and the OK reply, when the
	// refusal is lifted (permission-answer-relay in permission_answer.go).
	"permissionAnswer":   scrubPermissionAnswer,
	"batonError":         scrubBatonError,
	"conversationAppend": dropForRelay,
	"conversationDetail": dropForRelay,
	"conversationSearch": dropForRelay,
	"conversations":      dropForRelay,
	// A baton draft is the pane's task and what its agent last said, rendered as text.
	"batonDraft": dropForRelay,
	// The graph holds the live line of each pane, the text of each message
	// between agents and the text of each permission and question. Its commands
	// are refused to a relay window already; this is the second lock.
	"graph":      dropForRelay,
	"relayTeams": scrubRelayTeams,
	// A structured pane is for the desk until there is a sealed team socket.
	// The commands are refused to a relay window already; this is the second
	// lock if one is ever let through.
	"structured": dropForRelay,
	// A gitWarn names the programs a repository would run (hooks, filters, its
	// own git settings) and is the question the window that asked a git command
	// must answer. It is never sent to a relay window; this is the second lock.
	"gitWarn": dropForRelay,
}

func dropForRelay([]byte) []byte { return nil }

// scrubForRemote returns the message as a relay window may be sent it, or nil
// to send nothing. It is default-deny: a type with a scrub is rewritten by it, a
// type on relayPass is sent as it is, and any other type, including one that
// cannot be read, is dropped.
func scrubForRemote(data []byte) []byte {
	typ := messageType(data)
	if fn, ok := relayScrubs[typ]; ok {
		return fn(data)
	}
	if _, ok := relayPass[typ]; ok && hasOneTypeKey(data) {
		return data
	}
	return nil
}

// relayPass is every message type a relay window is sent as it is, because it
// carries nothing a pane's agent or task made, or is repository content (see
// below). A type added to the server is not sent to a relay window until it is
// put here or given a scrub; TestEveryMessageTypeIsClassifiedForTheRelay holds
// this list to what the server sends. The values say why each is safe.
//
// "keys" is here on purpose: it says which agents have an API key and where it
// came from (the environment, a file, the key store), and carries no key value.
var relayPass = map[string]string{
	"hello": "keys and settings", "prefs": "settings", "keys": "API key status", "keyTable": "key table",
	"artifacts": "whether the device may open the artifacts socket", "radarSupport": "a flag", "jevKey": "a flag",
	"remotePair": "pairing", "remoteOutcome": "relay result", "remoteDevices": "device list", "versions": "release list",
	"helpers": "helper apps", "helperPlan": "helper apps",
	"batonSaved":        "ids, a path and a count",
	"attachImageResult": "a path or a reason", "browse": "folder names", "recents": "project paths", "worktrees": "branches and paths",
	"ghProgress": "progress", "ghStatus": "gh install state",
	"agentStarted": "ids", "detached": "a flag",
	// The answers to a window's own version and to a command it sent that this server
	// does not know. Each holds only the two versions or the window's own clamped text.
	"apiMismatch": "two versions and a sentence", "unsupported": "the window's own command name, clamped",
	// Repository content, not conversation text: whether a phone is sent a diff
	// or an issue is a separate decision from T112.
	"changes": "git status", "diff": "a diff", "ghPR": "a pull request", "ghPRs": "pull requests", "ghIssue": "an issue", "ghIssues": "issues", "ghChecks": "check runs",
}

// relayDeskOnly is every type the server sends that a relay window is not:
// nothing sends them to one, and a relay window that is sent one is sent
// nothing. The test holds the list to what the server sends.
var relayDeskOnly = map[string]string{
	"team": "the team panel is refused to a relay window", "pushPrefs": "push preferences, for the sealed socket only", "deviceRoster": "the device list cut down for a sealed device only", "deviceRevoked": "how a sealed device unpairing itself ended",
	"teamGone": "a watched project that can no longer be read; the watch is refused to a relay window", "messages": "mail is refused to a relay window",
	"paneInfo": "refused to a relay window", "paneMatches": "refused to a relay window", "paneSend": "refused to a relay window",
	"structuredFiles":  "file names of a pane's directory, refused to a relay window",
	"noticeWithdraw":   "an approval for windows on this machine only",
	"approveChallenge": "the one-time question for allowing a device to approve, for windows on this machine only",
	"changesTeam":      "the changes view is refused to a relay window", "changesFiles": "the changes view is refused to a relay window",
	"diffHunks": "the changes view is refused to a relay window", "diffContext": "the changes view is refused to a relay window",
	"deskConfirm": "the question put to a window at the desk about a device's commit, push or pull", "gitConfirm": "where a device's commit, push or pull stands, written to /ws/sealed only",
	"deviceConfirm": "the question put to a paired device about a commit, push or pull, written to /ws/sealed only",
	"sealedHello":   "the first frame of /ws/sealed, written to that socket only", "sealedRefused": "the answer to a request /ws/sealed did not run, written to that socket only",
	"changesChecks": "the commands of a check file are for the person at the desk, and confirmChecks is refused to a relay window",
}

// messageType reads the type of a marshalled message. Every message here is a
// struct whose first field is the type, so it is read from the front; one that
// is not is parsed whole.
func messageType(data []byte) string {
	const head = `{"type":"`
	if rest, ok := bytes.CutPrefix(data, []byte(head)); ok {
		if i := bytes.IndexByte(rest, '"'); i >= 0 {
			return string(rest[:i])
		}
	}
	var m struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(data, &m) != nil {
		return ""
	}
	return m.Type
}

// scrubSummary is the one-line summary of a permission prompt or a waiting pane
// as a relay window is told it: what kind of thing, not the command, the file or
// the text. "Run: rm -rf build" is "Run a command, details on the desktop", and
// "Edit config.go" is "Edit a file, details on the desktop".
func scrubSummary(s string) string {
	switch {
	case s == "", s == "asking a question":
		return s
	case strings.HasPrefix(s, "blocked: "):
		return "Blocked, " + detailsOnDesktop
	case strings.HasPrefix(s, "Run: "):
		return "Run a command, " + detailsOnDesktop
	case strings.HasPrefix(s, "Edit "):
		return "Edit a file, " + detailsOnDesktop
	case strings.HasPrefix(s, "Write "):
		return "Write a file, " + detailsOnDesktop
	case strings.HasPrefix(s, "Use "):
		return "Use a tool, " + detailsOnDesktop
	}
	return "Waiting on a permission, " + detailsOnDesktop
}

// scrubPermission is a permission card as a relay window is told it: the tool
// and the summary, no command, description, file or diff, and no buttons. The
// answer is given at the desk, where the whole of it can be read.
func scrubPermission(p *permissionView) *permissionView {
	return &permissionView{
		Tool:     team.CleanLine(record.Redact(p.Tool), 40),
		Summary:  scrubSummary(p.Summary),
		Options:  []permissionOption{},
		Redacted: true,
	}
}

// scrubBackground keeps what the roster says of background work (its kind, its
// id, when it started and whether it is confirmed) and drops what the agent
// wrote for it: the command it runs, its description and what showed it ended.
func scrubBackground(work []backgroundView) []backgroundView {
	if len(work) == 0 {
		return work
	}
	out := slices.Clone(work)
	for i := range out {
		out[i].Description, out[i].Command, out[i].Evidence = "", "", ""
	}
	return out
}

// scrubPane makes one pane's view fit for the relay. What the agent said or was
// asked is cleared whatever the kind of pane: the live line, the opening
// prompt, the last reply and the question. The error is the process's own (an
// exit code, a failed start), not the conversation, and is redacted.
func scrubPane(pv *paneView) {
	if pv.Permission != nil || pv.Ask != nil {
		pv.DetailsOnDesktop = true
	}
	if pv.Permission != nil {
		pv.Permission = scrubPermission(pv.Permission)
	}
	// A question is not sent. A window with no ask draws "waiting for you" and
	// says to open the terminal, as docs/remote.md describes.
	pv.Ask = nil

	scrubPaneNames(pv)
	pv.Detail, pv.Task = "", ""
	if pv.Last != nil {
		// The phone's unread dot is worked out from the time of the last reply,
		// so the time and kind stay and the words go.
		pv.Last = &lastReplyView{TS: pv.Last.TS, Kind: pv.Last.Kind}
	}
	pv.Err = record.Redact(pv.Err)
	pv.BackgroundWork = scrubBackground(pv.BackgroundWork)
	pv.BackgroundEnded = scrubBackground(pv.BackgroundEnded)
	if pv.Structured {
		// A structured pane has no sealed terminal connection yet, so nothing
		// it said leaves the desk: only the roster fields stay.
		pv.DetailsOnDesktop = true
		pv.Permission = nil
		pv.Last = nil
		pv.Err = ""
	}
}

// scrubPaneNames redacts the text of a pane view that a person or an agent chose:
// its name, its peer name, its project, its branch, its directory and what the
// conflict radar names. A secret in a directory name or a branch is as much a
// secret on the phone.
func scrubPaneNames(pv *paneView) {
	pv.Name, pv.PeerName = capName(pv.Name), capName(pv.PeerName)
	// A label made from the task is the start of the task, which is not sent.
	if pv.LabelAuto {
		pv.Label = ""
	}
	pv.Label, pv.LabelAuto = capName(pv.Label), false
	pv.Project, pv.Branch, pv.Cwd = record.Redact(pv.Project), record.Redact(pv.Branch), record.Redact(pv.Cwd)
	if len(pv.Conflicts) > 0 {
		cs := make([]conflictView, len(pv.Conflicts))
		for i, c := range pv.Conflicts {
			c.Name, c.Branch = record.Redact(c.Name), record.Redact(c.Branch)
			c.Paths = slices.Clone(c.Paths)
			for j := range c.Paths {
				c.Paths[j] = record.Redact(c.Paths[j])
			}
			cs[i] = c
		}
		pv.Conflicts = cs
	}
}

func scrubStateMsg(data []byte) []byte {
	var m stateMsg
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	for id, pv := range m.Panes {
		scrubPane(&pv)
		m.Panes[id] = pv
	}
	scrubTabs(m.Tabs, m.Panes)
	// The search is of a conversation, which this window is not sent.
	m.CanSearchConversation = false
	out, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return out
}

func scrubAgentsMsg(data []byte) []byte {
	var m agentsMsg
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	for i := range m.Items {
		it := &m.Items[i]
		it.Waiting = scrubSummary(it.Waiting)
		it.Name, it.Branch = capName(it.Name), record.Redact(it.Branch)
		it.Project, it.Root = record.Redact(it.Project), record.Redact(it.Root)
		title := it.Tab
		it.Tab = "Tab"
		if it.TabNamed {
			it.Tab = capName(title)
		} else if it.Name != "" {
			it.Tab = it.Name
		}
		it.Detail = ""
		it.BackgroundWork = scrubBackground(it.BackgroundWork)
		it.BackgroundEnded = scrubBackground(it.BackgroundEnded)
	}
	out, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return out
}

// scrubConversationPage turns a page into the answer for a pane with no
// conversation to show: unsupported, no entries, no cursor. A phone that gets it
// falls back to the terminal.
func scrubConversationPage(data []byte) []byte {
	var m conversationPageMsg
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	out, err := json.Marshal(conversationPageMsg{Type: "conversationPage", ID: m.ID, Entries: []transcript.Entry{}})
	if err != nil {
		return nil
	}
	return out
}

// conversationsOnDesktop is what a relay window is told when it asks for a
// conversation. The new shell matches on its start to draw one plain line.
const conversationsOnDesktop = "Conversations are shown on the desktop only for now"

// remoteTextCommands are the commands a relay window is refused whatever its
// role, because each one would send conversation text back. conversationClose
// is not here: it sends nothing and only undoes an open. A relay window has no
// watcher, so it does nothing.
var remoteTextCommands = map[string]bool{
	"conversationOpen":   true,
	"conversationOlder":  true,
	"conversationDetail": true,
	"conversationSearch": true,
	"conversations":      true,
	"makeBaton":          true,
}

// relayRefusedCommands are the commands a relay window is refused outright,
// whatever its role, for a reason other than conversation text (those are
// remoteTextCommands). Each is answered with a notice and does nothing. The
// catalog marks them with relayRefused, so a client does not offer them. The
// value says why.
//
// Commands that are refused only for a folder outside the known projects are not
// here: they are remotePathFields, and the catalog marks them relayPathGated.
var relayRefusedCommands = map[string]string{
	"sendPrompt":          "text typed into a pane is the desk's, as paneSend is (stage 0, F1)",
	"recordPane":          "turning recording on is acknowledged at the desk (stage 0, F3)",
	"remoteRevoke":        "unpairing a device is done at the desk (stage 0, F2)",
	"remoteRename":        "renaming a device is done at the desk (stage 0, F2)",
	"remoteReconnect":     "trying the relay again is done at the desk (stage 0, F2)",
	"remotePair":          "a pairing code, for a device or for a desktop, is made at the desk (stage 0, finding 5)",
	"commit":              "a commit from a device is asked of the person at the desk, and only the sealed socket carries it (stage 6)",
	"gitPush":             "a push from a device is asked of the person at the desk, and only the sealed socket carries it (stage 6)",
	"gitPull":             "a pull from a device is asked of the person at the desk, and only the sealed socket carries it (stage 6)",
	"ghPRComment":         "a comment on GitHub from a device is asked of the person at the desk, and only the sealed socket carries it (stage 8)",
	"ghIssueComment":      "a comment on GitHub from a device is asked of the person at the desk, and only the sealed socket carries it (stage 8)",
	"deskConfirmAnswer":   "the answer to a device's commit, push or pull is the desk's alone (stage 6)",
	"deviceConfirmAnswer": "a device's yes or no to a commit, push or pull is taken on the sealed socket only",
	"startAgent":          "a task is a prompt the relay could read or forge, so starting an agent is for the sealed socket (stage 3)",
}

// refuseRemoteText answers a relay window's conversation command with a plain
// refusal and reports whether it did. A conversationOpen is answered with the
// page a pane with no chat view gets, which is what the phone already draws as
// its way back to the terminal; the others get the notice.
func (c *controlClient) refuseRemoteText(cmd command) bool {
	if !c.remote || !remoteTextCommands[cmd.Cmd] || c.liftsRelayRefusal(cmd.Cmd) {
		return false
	}
	if cmd.Cmd == "conversationOpen" {
		c.sendJSON(conversationPageMsg{Type: "conversationPage", ID: cmd.ID, Entries: []transcript.Entry{}})
		return true
	}
	// Round the outgoing filter, which drops a notice for a viewer: this one is
	// the answer to the window's own request and says nothing about the desk.
	if data, err := json.Marshal(noticeMsg{Type: "notice", Text: conversationsOnDesktop, Error: true}); err == nil {
		c.putMessage(data)
	}
	return true
}

// maxRemoteName is how much of a pane's name or peer name a relay window is
// sent. A person or an agent chose the name, so it can be any length of text.
const maxRemoteName = 40

// capName is a name as a relay window or a push is sent it: safeLine, so format
// characters are dropped and a new line becomes a space before the redactor
// runs, which a secret split by one cannot get past.
func capName(s string) string { return safeLine(s, maxRemoteName) }

// scrubTabs replaces the title of each tab a person did not name. Such a title
// is made from the first words of the opening prompt, so a relay window is
// sent the name of the pane in focus instead, which is its folder.
func scrubTabs(tabs []tabView, panes map[string]paneView) {
	for i := range tabs {
		if tabs[i].Named {
			tabs[i].Title = capName(tabs[i].Title)
			continue
		}
		tabs[i].Title = "Tab"
		if pv, ok := panes[tabs[i].Focus]; ok && pv.Name != "" {
			tabs[i].Title = pv.Name
		}
	}
}

// maxRemoteNotice is how much of a notice's text or a baton's error a relay
// window is sent.
const maxRemoteNotice = 400

// scrubNotice redacts and cuts the text of a notice, and leaves every other field
// as it was.
func scrubNotice(data []byte) []byte { return cutField(data, "text") }

// scrubTeamGone cuts the reason a watched project can no longer be read to a
// redacted line.
func scrubTeamGone(data []byte) []byte { return cutField(data, "error") }

// scrubBatonError does the same for the reason a baton command failed.
func scrubBatonError(data []byte) []byte { return cutField(data, "error") }

// cutField redacts one string field of a message and cuts it to a line. A message
// that cannot be read, or has no such field, is dropped.
func cutField(data []byte, field string) []byte {
	var m map[string]any
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	text, ok := m[field].(string)
	if !ok {
		return nil
	}
	m[field] = safeLine(text, maxRemoteNotice)
	out, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return out
}

// scrubTeamResult keeps the refusal a relay window is given for a team command
// and drops any answer that holds data.
func scrubTeamResult(data []byte) []byte {
	var m teamResultMsg
	if json.Unmarshal(data, &m) != nil || m.OK || m.Error == "" {
		return nil
	}
	out, err := json.Marshal(teamResultMsg{Type: "teamResult", Req: m.Req, Op: m.Op, Error: safeLine(m.Error, maxRemoteNotice), Code: m.Code})
	if err != nil {
		return nil
	}
	return out
}

// sealedActOps are the teamResult ops a device that may act is told succeeded.
var sealedActOps = map[string]bool{
	"structuredCancel": true, "structuredQueueEdit": true, "structuredQueueRemove": true,
	"structuredQueueClear": true, "structuredQueueSendNow": true,
	"structuredShellRun": true, "structuredShellStop": true, "structuredShellRemove": true, "structuredShellSend": true,
	"structuredResume": true, "structuredNewConversation": true,
	"msgSend": true, "msgSeen": true,
}

// maxSessionsSealed is how many past conversations of a pane's folder a sealed
// device is sent, and maxSessionTitle how much of each title.
const (
	maxSessionsSealed = 50
	maxSessionTitle   = 200
)

// scrubTeamResultSealed is scrubTeamResult for the sealed socket, which also
// keeps the one answer that is a read: the list structuredSessions gives. Its
// ids and titles are cleaned to a line and redacted, and the list is cut.
func scrubTeamResultSealed(data []byte) []byte {
	var m teamResultMsg
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	if m.OK && m.Op == "structuredSessions" {
		out := teamResultMsg{Type: "teamResult", Req: m.Req, Op: m.Op, OK: true}
		for i, v := range m.Sessions {
			if i == maxSessionsSealed {
				break
			}
			out.Sessions = append(out.Sessions, sessionView{ID: safeLine(v.ID, 200), Title: safeLine(v.Title, maxSessionTitle), Updated: safeLine(v.Updated, 40), Current: v.Current})
		}
		b, err := json.Marshal(out)
		if err != nil {
			return nil
		}
		return b
	}
	return scrubTeamResult(data)
}

// scrubTeamResultAct is scrubTeamResult for a sealed device that may act: it keeps
// a refusal as before, and the plain success of the ops tier B runs. Any other
// answer, which would hold team data, is dropped.
func scrubTeamResultAct(data []byte) []byte {
	var m teamResultMsg
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	if m.OK && m.Op == "structuredSessions" {
		return scrubTeamResultSealed(data)
	}
	if m.OK {
		if !sealedActOps[m.Op] {
			return nil
		}
		return mustMarshal(teamResultMsg{Type: "teamResult", Req: m.Req, Op: m.Op, OK: true})
	}
	return scrubTeamResultSealed(data)
}

// safeLine is a free-text string as a relay window is sent it: made one line,
// redacted, then cut. The order matters. Normalising first drops the format
// characters (a zero-width space, a bidi override) that could split a secret so
// the redactor misses it, which dropping them after the redactor would put
// back together.
func safeLine(s string, max int) string {
	return cutAt(record.Redact(normaliseLine(s)), max)
}

// normaliseLine makes s one line. Format characters (a bidi override, a
// zero-width joiner) are dropped, not made a space; control characters and runs
// of white space, a new line among them, become one space, so words are never
// joined.
func normaliseLine(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.Is(unicode.Cf, r) {
			continue
		}
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			space = b.Len() > 0
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

// cutAt cuts s to at most max characters. A cut falls at a space when there is
// one in the last 40 characters, and is marked with an ellipsis.
func cutAt(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	runes = runes[:max-1]
	for i := len(runes) - 1; i >= 0 && i >= len(runes)-40; i-- {
		if runes[i] == ' ' {
			runes = runes[:i]
			break
		}
	}
	return string(runes) + "…"
}

// scrubPermissionAnswer keeps the refusal of a permission answer and drops an
// answer that was given or has no reason: the reason is redacted and cut to a
// line.
func scrubPermissionAnswer(data []byte) []byte {
	var m permissionAnswerMsg
	if json.Unmarshal(data, &m) != nil || m.OK || m.Error == "" {
		return nil
	}
	out, err := json.Marshal(permissionAnswerMsg{Type: "permissionAnswer", Req: m.Req, ID: m.ID, CardSeq: m.CardSeq, RequestID: m.RequestID,
		Error: safeLine(m.Error, maxRemoteNotice)})
	if err != nil {
		return nil
	}
	return out
}

// hasOneTypeKey reports whether a message is a JSON object with exactly one key
// that is "type" in any case. Go reads a repeated key as the last one and, for a
// struct, matches a key without regard to case; a browser's JSON.parse takes the
// last of two exact keys. So a message with two could be classified as one type
// here and read as another there; a message sent as it is must not be one.
func hasOneTypeKey(data []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	n := 0
	for dec.More() {
		tok, err := dec.Token()
		key, ok := tok.(string)
		if err != nil || !ok {
			return false
		}
		if strings.EqualFold(key, "type") {
			n++
		}
		var skip json.RawMessage
		if dec.Decode(&skip) != nil {
			return false
		}
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return false
	}
	_, err := dec.Token()
	return n == 1 && err == io.EOF
}
