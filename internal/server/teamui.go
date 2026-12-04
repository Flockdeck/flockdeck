package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/internal/hooks"
	"github.com/jmwri/flockdeck/internal/team"
	"github.com/jmwri/flockdeck/internal/workspace"
)

// This file is the desktop side of the Team panel: a project's roster and
// messages, read for the window and changed by the person at it.
//
// The person acts as team.UserSender. Every change goes through
// Workspace.UserMessage and UserSeeMessage, which run the operations the panes'
// own `flockdeck msg` runs, so who may do what, the size limits and the notices
// to the panes are not repeated here.
// What is here is the shape of the answers, the checks on what a window sends,
// and the subscription that keeps an open panel current.
//
// The panel is for the machine Flockdeck runs on. A window reached through the
// relay is refused every command here, and the remote protocol gains nothing.

// Limits on what the panel is sent. They bound a push, which goes out whenever
// anything in the project changes.
const (
	// maxTeamMessages is how many messages a push lists, newest first.
	maxTeamMessages = 100
	// maxTeamMessageList is the most a messageList may ask for.
	maxTeamMessageList = 200
	// teamTextCut is how much of a message a list carries. Longer messages are
	// marked cut, and msgList with an id has the whole text.
	teamTextCut = 600
	// teamInterval is the shortest gap between two pushes to the panel. The
	// state push is held to a tenth of a second and the panel does more work
	// for each, so a team in full flow is shown at most twice a second.
	teamInterval = 500 * time.Millisecond
)

// teamDeskOnly is what a window reached through the relay is told.
const teamDeskOnly = "The Team panel is used on the machine Flockdeck runs on, not from a window reached through the relay"

// teamDeskOnlyCode is the Code of that refusal.
const teamDeskOnlyCode = "deskOnly"

// teamActorView is who did something, as the panel draws it. User is the person
// at the window, whom the panel shows as "you".
type teamActorView struct {
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
	Pane string `json:"pane,omitempty"`
	User bool   `json:"user,omitempty"`
}

// teamRosterView is one agent pane of the project.
type teamRosterView struct {
	Pane   string `json:"pane"`
	Name   string `json:"name"`
	Peer   string `json:"peer,omitempty"`
	Role   string `json:"role,omitempty"`
	Agent  string `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
	Status string `json:"status"`
	// Activity is what the pane is drawn as doing, as everywhere else.
	Activity workspace.Activity `json:"activity"`
	Branch   string             `json:"branch,omitempty"`
	// Finished says Close finished panes would close it.
	Finished bool `json:"finished,omitempty"`
	Locked   bool `json:"locked,omitempty"`
	// Unread is how many messages wait in its inbox.
	Unread int `json:"unread,omitempty"`
}

// teamMessageView is one message. To is the pane it was delivered to.
type teamMessageView struct {
	ID     int           `json:"id"`
	From   teamActorView `json:"from"`
	System bool          `json:"system,omitempty"`
	To     string        `json:"to"`
	ToName string        `json:"toName,omitempty"`
	ToRole string        `json:"toRole,omitempty"`
	Time   string        `json:"time"`
	Text   string        `json:"text"`
	Cut    bool          `json:"cut,omitempty"`
	// Read is the recipient's: it has read the message. Seen is the window's own
	// mark, which the agent knows nothing of.
	Read bool `json:"read,omitempty"`
	Seen bool `json:"seen,omitempty"`
	// Delivery is the message's delivery state (see team.Message.Delivery) and
	// Route how it reaches its receiver: "prompt" for a structured pane, absent for
	// a terminal one. StopReason is how the newest turn that carried a prompt
	// message ended, and Attempts how many turns it has begun. They are how the
	// sender sees what became of what it sent.
	Delivery   string `json:"delivery,omitempty"`
	Route      string `json:"route,omitempty"`
	StopReason string `json:"stopReason,omitempty"`
	Attempts   int    `json:"attempts,omitempty"`
}

// teamCounts is the roster and the messages in numbers, for the tab labels.
type teamCounts struct {
	Panes    int `json:"panes"`
	Live     int `json:"live"`
	Messages int `json:"messages"`
	Unread   int `json:"unread"`
	// Unseen is the messages the person at the window has not marked seen,
	// leaving out their own. Unread is the messages their recipients have not read.
	Unseen int `json:"unseen"`
}

// teamMsg is the Team panel's whole picture of a project: what a teamSnapshot is
// answered with and what a subscribed panel is pushed.
type teamMsg struct {
	Type    string `json:"type"`
	Root    string `json:"root"`
	Project string `json:"project"`
	// HasManager says a live pane is in the manager role.
	HasManager bool              `json:"hasManager"`
	Roster     []teamRosterView  `json:"roster"`
	Counts     teamCounts        `json:"counts"`
	Messages   []teamMessageView `json:"messages"`
	// MessagesHidden counts the older messages left out.
	MessagesHidden int `json:"messagesHidden,omitempty"`
}

// teamMessagesMsg answers msgList.
type teamMessagesMsg struct {
	Type     string            `json:"type"`
	Root     string            `json:"root"`
	Messages []teamMessageView `json:"messages"`
	Hidden   int               `json:"hidden,omitempty"`
}

// teamResultMsg answers a command that changes something, or any that was
// refused. Error is a sentence for the panel to show beside what was asked.
type teamResultMsg struct {
	Type  string `json:"type"`
	Req   string `json:"req,omitempty"`
	Op    string `json:"op"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	// Code names why a command was refused, for a client that must not match
	// on Error's wording. The only value is teamDeskOnlyCode.
	Code    string `json:"code,omitempty"`
	Sent    int    `json:"sent,omitempty"`
	Warning string `json:"warning,omitempty"`
	// Path, Entries and Redacted answer structuredExport: the file written, how
	// many entries it holds and how many values the redactor replaced.
	Path     string `json:"path,omitempty"`
	Entries  int    `json:"entries,omitempty"`
	Redacted int    `json:"redacted,omitempty"`
	// Info answers structuredInfo: the agent's facts as plain text.
	Info string `json:"info,omitempty"`
	// Rules answers structuredRules: the allow-always rules, redacted and cut.
	// Revoked answers structuredRuleRevoke with the id that was dropped.
	Rules   []structuredRuleView `json:"rules,omitempty"`
	Revoked string               `json:"revoked,omitempty"`
	// Text answers structuredRewind: the text of the prompt that was taken back,
	// for the person to send again. Pane, below, answers structuredFork with the
	// new pane's id.
	Text string `json:"text,omitempty"`
	// Cut says Text was cut because the prompt was longer than is sent back.
	Cut bool `json:"cut,omitempty"`
	// Files answers structuredRewindFiles with the files going back would change,
	// and a structuredRewind refused because the files differ from the list it
	// carried with the list as it is now (API 1.35). Restore says what a
	// structuredRewind with restoreFiles did to the files.
	Files []rewindFileView `json:"files,omitempty"`
	// NestedRepos names submodules and nested repositories that differ and are not
	// touched. Blocked names the files that make a restore unsafe, each with why.
	NestedRepos []string            `json:"nestedRepos,omitempty"`
	Blocked     []rewindBlockedView `json:"blocked,omitempty"`
	Restore     *rewindRestoreView  `json:"restore,omitempty"`
	// Sessions answers structuredSessions: the folder's past conversations, newest first.
	Sessions []sessionView `json:"sessions,omitempty"`
	// Pane and Message name the message a mark-seen changed.
	Pane    string `json:"pane,omitempty"`
	Message int    `json:"message,omitempty"`
	// Closed counts the panes teamClose closed, and Skipped says why it left
	// each of the others open.
	Closed  int      `json:"closed,omitempty"`
	Skipped []string `json:"skipped,omitempty"`
}

// cutAtRune cuts s to at most n bytes on a rune boundary and says whether it cut.
func cutAtRune(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n], true
}

// messageViewOf describes a message. members names the panes it went to.
func messageViewOf(m team.Message, members []team.Member, cut int) teamMessageView {
	v := teamMessageView{
		ID: m.ID, To: m.To, Time: m.Time.Format(time.RFC3339), Read: m.Read, Seen: m.Seen, System: m.System(),
		Delivery: m.Delivery(), Route: m.Route, StopReason: m.StopReason, Attempts: m.Attempts,
		From: teamActorView{Name: team.AgentLabel(m.From.Name), Role: m.From.Role, Pane: m.From.Pane, User: m.From.User},
	}
	if m.System() {
		v.From.Name = team.System
	} else if m.From.User {
		v.From.Name = team.UserName
	}
	v.Text, v.Cut = m.Text, false
	if cut > 0 {
		v.Text, v.Cut = cutAtRune(m.Text, cut)
	}
	for _, mem := range members {
		if mem.Pane == m.To {
			v.ToName, v.ToRole = mem.Label(), mem.Role
		}
	}
	return v
}

// teamRosterBase describes the panes of a project, with what the inboxes add to
// each left to teamBuild. key says whether any of it changed.
func (s *Server) teamRosterBase(root string) (members []team.Member, rows []teamRosterView, key string, err error) {
	ws := s.ws
	members, err = ws.TeamMembers(root)
	if err != nil {
		return nil, nil, "", err
	}
	var k strings.Builder
	rows = make([]teamRosterView, 0, len(members))
	for _, m := range members {
		rv := teamRosterView{
			Pane: m.Pane, Name: m.Label(), Role: m.Role, Agent: m.Agent, Model: m.Model, Status: m.Status,
		}
		if m.Peer != "" && m.Name != m.Peer {
			rv.Peer = m.Name
		}
		if p := ws.Pane(m.Pane); p != nil {
			rv.Activity = ws.Runtime(p).Activity()
			rv.Branch = p.Branch
			rv.Locked = p.Locked
			rv.Finished = ws.PaneFinished(m.Pane)
		}
		fmt.Fprintf(&k, "%s|%s|%s|%s|%s|%s|%s|%s|%s|%v|%v;", rv.Pane, rv.Name, rv.Peer, rv.Role, rv.Agent, rv.Model,
			rv.Status, rv.Activity, rv.Branch, rv.Locked, rv.Finished)
		rows = append(rows, rv)
	}
	for _, p := range ws.Projects() {
		if p.Root == root {
			k.WriteString("project:" + p.Name)
		}
	}
	return members, rows, k.String(), nil
}

// teamPayload reads the project at root, whole. It must run on the workspace
// goroutine. teamData is what the panel's commands and pushes use: it keeps the
// result until the roster or an inbox changes.
func (s *Server) teamPayload(root string) (teamMsg, error) {
	ws := s.ws
	root, err := ws.TeamRoot(root)
	if err != nil {
		return teamMsg{}, err
	}
	members, rows, _, err := s.teamRosterBase(root)
	if err != nil {
		return teamMsg{}, err
	}
	return s.teamBuild(root, members, rows)
}

func (s *Server) teamBuild(root string, members []team.Member, rows []teamRosterView) (teamMsg, error) {
	ws := s.ws
	msg := teamMsg{Type: "team", Root: root, HasManager: team.HasManager(members),
		Roster: rows, Messages: []teamMessageView{}}
	for _, p := range ws.Projects() {
		for _, m := range p.Members {
			if m.Root == root {
				msg.Project = p.Name
			}
		}
		if p.Root == root && msg.Project == "" {
			msg.Project = p.Name
		}
	}

	// The messages, newest first.
	all, _, err := ws.TeamMessages(root)
	if err != nil {
		return teamMsg{}, err
	}
	msg.Counts.Messages = len(all)
	unread := map[string]int{}
	for _, m := range all {
		if m.Unread() {
			msg.Counts.Unread++
			unread[m.To]++
		}
		if !m.Seen && !m.From.User {
			msg.Counts.Unseen++
		}
	}
	slices.Reverse(all)
	if len(all) > maxTeamMessages {
		msg.MessagesHidden = len(all) - maxTeamMessages
		all = all[:maxTeamMessages]
	}
	for _, m := range all {
		msg.Messages = append(msg.Messages, messageViewOf(m, members, teamTextCut))
	}

	for i := range msg.Roster {
		r := &msg.Roster[i]
		r.Unread = unread[r.Pane]
		msg.Counts.Panes++
		if r.Status != "exited" {
			msg.Counts.Live++
		}
	}
	return msg, nil
}

// teamCached is a project's picture as it was last built, and what it was built
// from.
type teamCached struct {
	stamp string
	data  []byte
}

// teamData is the encoded picture of the project at root. It reads the roster,
// takes the inboxes' revision, and returns what it built last when neither it
// nor the roster has changed: an agent's output wakes
// the push many times a second, and almost none of those change the team. It
// must run on the workspace goroutine.
func (s *Server) teamData(root string) (resolved string, data []byte, err error) {
	ws := s.ws
	resolved, err = ws.TeamRoot(root)
	if err != nil {
		return "", nil, err
	}
	members, rows, key, err := s.teamRosterBase(resolved)
	if err != nil {
		return "", nil, err
	}
	stamp := fmt.Sprintf("%s#%d", key, ws.TeamMessageRev())
	if c, ok := s.teamCache[resolved]; ok && c.stamp == stamp {
		return resolved, c.data, nil
	}
	msg, err := s.teamBuild(resolved, members, rows)
	if err != nil {
		return "", nil, err
	}
	data, err = json.Marshal(msg)
	if err != nil {
		return "", nil, err
	}
	if s.teamCache == nil {
		s.teamCache = map[string]teamCached{}
	}
	s.teamCache[resolved] = teamCached{stamp, data}
	return resolved, data, nil
}

// teamCommand answers the commands of the Team panel. A window reached through
// the relay is refused all of them.
func (s *Server) teamCommand(c *controlClient, cmd command) {
	if c.limited() && !c.liftsRelayRefusal(cmd.Cmd) {
		c.sendJSON(teamResultMsg{Type: "teamResult", Req: cmd.Req, Op: cmd.Cmd, Error: teamDeskOnly, Code: teamDeskOnlyCode})
		c.notify(teamDeskOnly, true)
		return
	}
	switch cmd.Cmd {
	case "teamSnapshot":
		s.teamSnapshot(c, cmd)
	case "teamWatch":
		s.teamWatch(c, cmd)
	case "teamUnwatch":
		s.do(func() { c.teamRoot, c.teamSent = "", nil })
	case "msgList":
		s.msgList(c, cmd)
	case "msgSend":
		s.msgSend(c, cmd)
	case "msgSeen":
		s.msgSeen(c, cmd)
	case "teamClose":
		s.teamClose(c, cmd)
	}
}

// refuse answers a team command that cannot be done, to the window that sent it.
func refuse(c *controlClient, cmd command, err error) {
	c.sendJSON(teamResultMsg{Type: "teamResult", Req: cmd.Req, Op: cmd.Cmd, Error: err.Error()})
}

// teamSnapshot answers with the whole picture of the project.
func (s *Server) teamSnapshot(c *controlClient, cmd command) {
	type out struct {
		data []byte
		err  error
	}
	r, ok := ask(s, func() out {
		_, data, err := s.teamData(cmd.Root)
		return out{data, err}
	})
	if !ok {
		return
	}
	if r.err != nil {
		refuse(c, cmd, r.err)
		return
	}
	c.send(r.data)
}

// teamWatch subscribes the window to the project: it is sent the picture now and
// again whenever the project's roster or messages change, at most every
// teamInterval. One project at a time; watching another replaces it.
func (s *Server) teamWatch(c *controlClient, cmd command) {
	s.do(func() {
		root, data, err := s.teamData(cmd.Root)
		if err != nil {
			c.teamRoot, c.teamSent = "", nil
			refuse(c, cmd, err)
			return
		}
		c.teamRoot, c.teamSent = root, nil
		if c.trySend(data) {
			c.teamSent = data
		} else {
			s.armTeam()
		}
	})
}

// teamGoneMsg is what teamGone sends.
type teamGoneMsg struct {
	Type  string `json:"type"`
	Root  string `json:"root"`
	Error string `json:"error"`
}

// teamGone is what a window watching a project is sent when the project can no
// longer be read, a closed one above all, so that it shows that and not the last
// picture.
func teamGone(root string, err error) []byte {
	data, _ := json.Marshal(teamGoneMsg{Type: "teamGone", Root: root, Error: err.Error()})
	return data
}

// armTeam arranges for a push in a moment, once.
func (s *Server) armTeam() {
	if s.teamArmed {
		return
	}
	s.teamArmed = true
	wait := max(teamInterval-time.Since(s.teamAt), 50*time.Millisecond)
	time.AfterFunc(wait, func() {
		s.do(func() {
			s.teamArmed = false
			s.pushTeam()
		})
	})
}

// pushTeam sends every subscribed window the picture of its project when it has
// changed. It must run on the workspace goroutine, and is called with each state
// push; the picture is looked at at most every teamInterval, and a push that came
// too soon is made when the interval is up.
//
// A window is marked as having a picture only when that picture was queued for
// it: a window whose queue was full is sent it again, rather than the push being
// skipped as unchanged next time. A project that can no longer be read is told
// to the window once.
func (s *Server) pushTeam() {
	watching := false
	clients := s.greetedClients()
	for _, c := range clients {
		if c.teamRoot != "" {
			watching = true
		}
	}
	if !watching {
		s.teamCache = nil
		return
	}
	if time.Since(s.teamAt) < teamInterval {
		s.armTeam()
		return
	}
	s.teamAt = time.Now()
	type built struct {
		data []byte
		err  error
	}
	cache := map[string]built{}
	retry := false
	for _, c := range clients {
		if c.teamRoot == "" {
			continue
		}
		b, ok := cache[c.teamRoot]
		if !ok {
			_, data, err := s.teamData(c.teamRoot)
			b = built{data, err}
			cache[c.teamRoot] = b
		}
		data := b.data
		if b.err != nil {
			data = teamGone(c.teamRoot, b.err)
		}
		if bytes.Equal(data, c.teamSent) {
			continue
		}
		if c.trySend(data) {
			c.teamSent = data
		} else {
			retry = true
		}
	}
	// Pictures kept for projects nobody watches any more are let go.
	for root := range s.teamCache {
		if _, ok := cache[root]; !ok {
			delete(s.teamCache, root)
		}
	}
	if retry {
		s.armTeam()
	}
}

// msgList answers with the project's messages, newest first, or with the whole
// text of the one message named by MsgID.
func (s *Server) msgList(c *controlClient, cmd command) {
	type out struct {
		msg teamMessagesMsg
		err error
	}
	r, ok := ask(s, func() out {
		all, members, err := s.ws.TeamMessages(cmd.Root)
		if err != nil {
			return out{err: err}
		}
		m := teamMessagesMsg{Type: "messages", Root: cmd.Root, Messages: []teamMessageView{}}
		if cmd.MsgID > 0 {
			for _, x := range all {
				if x.ID == cmd.MsgID {
					m.Messages = append(m.Messages, messageViewOf(x, members, 0))
				}
			}
			if len(m.Messages) == 0 {
				return out{err: fmt.Errorf("no message #%d in this project", cmd.MsgID)}
			}
			return out{msg: m}
		}
		limit := cmd.Size
		if limit <= 0 || limit > maxTeamMessageList {
			limit = maxTeamMessages
		}
		slices.Reverse(all)
		if len(all) > limit {
			m.Hidden = len(all) - limit
			all = all[:limit]
		}
		for _, x := range all {
			m.Messages = append(m.Messages, messageViewOf(x, members, teamTextCut))
		}
		return out{msg: m}
	})
	if !ok {
		return
	}
	if r.err != nil {
		refuse(c, cmd, r.err)
		return
	}
	c.sendJSON(r.msg)
}

// msgSend sends a message from the person to a pane, a name or a role of the
// project.
func (s *Server) msgSend(c *controlClient, cmd command) {
	type out struct {
		res hooks.MsgResult
		err error
	}
	r, ok := ask(s, func() out {
		if !c.stillMay() {
			return out{err: errors.New(e2eNotAllowed)}
		}
		res, err := s.ws.UserMessage(cmd.Root, cmd.Target, cmd.Text)
		return out{res, err}
	})
	if !ok {
		return
	}
	if r.err != nil {
		refuse(c, cmd, r.err)
		return
	}
	warn := ""
	if len(r.res.Failed) > 0 {
		warn = "Not delivered to " + strings.Join(r.res.Failed, "; ")
	}
	c.sendJSON(teamResultMsg{Type: "teamResult", Req: cmd.Req, Op: cmd.Cmd, OK: true, Sent: len(r.res.Sent), Warning: warn})
	s.wakeAsked()
}

// msgSeen marks one message seen by the person at the window: ID is the pane
// whose inbox it is in and MsgID the message. The agent's own unread mark and
// its inbox are not touched.
func (s *Server) msgSeen(c *controlClient, cmd command) {
	r, ok := ask(s, func() error {
		_, err := s.ws.UserSeeMessage(cmd.Root, cmd.ID, cmd.MsgID)
		return err
	})
	if !ok {
		return
	}
	if r != nil {
		refuse(c, cmd, r)
		return
	}
	c.sendJSON(teamResultMsg{Type: "teamResult", Req: cmd.Req, Op: cmd.Cmd, OK: true, Pane: cmd.ID, Message: cmd.MsgID})
	s.wakeAsked()
}

// teamClose closes the panes named in Panes that are finished now. The window
// asks from a roster that may be a moment old, so each is judged again here.
func (s *Server) teamClose(c *controlClient, cmd command) {
	type out struct {
		closed  int
		skipped []string
		err     error
	}
	r, ok := ask(s, func() out {
		if !c.stillMay() {
			return out{err: errors.New(e2eNotAllowed)}
		}
		n, skipped, err := s.ws.CloseFinishedIn(cmd.Root, cmd.Panes)
		return out{n, skipped, err}
	})
	if !ok {
		return
	}
	if r.err != nil {
		refuse(c, cmd, r.err)
		return
	}
	c.sendJSON(teamResultMsg{Type: "teamResult", Req: cmd.Req, Op: cmd.Cmd, OK: true, Closed: r.closed, Skipped: r.skipped})
	s.wakeAsked()
}
