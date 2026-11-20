package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/session"
)

// watcher registers a window of the test as one the server pushes to.
func (e *teamEnv) watcher(t *testing.T, queue int) *controlClient {
	t.Helper()
	c := &controlClient{out: make(chan []byte, queue)}
	e.srv.mu.Lock()
	e.srv.clients[c] = true
	e.srv.mu.Unlock()
	t.Cleanup(func() {
		e.srv.mu.Lock()
		delete(e.srv.clients, c)
		e.srv.mu.Unlock()
	})
	return c
}

func typeOf(raw []byte) string {
	var head struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(raw, &head)
	return head.Type
}

// A window whose queue was full when a picture was pushed is sent it again: the
// push is not skipped as unchanged next time.
func TestAPushToAFullQueueIsSentAgain(t *testing.T) {
	e := newTeamEnv(t)
	c := e.watcher(t, 1)
	c.out <- []byte(`{"type":"filler"}`)
	ask(e.srv, func() bool {
		c.teamRoot = e.root
		e.srv.teamAt = time.Time{}
		e.srv.pushTeam()
		return true
	})
	if sent, _ := ask(e.srv, func() bool { return c.teamSent != nil }); sent {
		t.Fatal("a picture the queue refused was marked as sent")
	}
	// The window catches up; with no other change the server comes back for it.
	<-c.out
	select {
	case raw := <-c.out:
		if typeOf(raw) != "team" {
			t.Fatalf("got %s", raw)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the picture was never sent again")
	}
	if sent, _ := ask(e.srv, func() bool { return c.teamSent != nil }); !sent {
		t.Error("the picture that was queued is not marked as sent")
	}
}

func TestAWatchedProjectThatClosesIsToldToThePanel(t *testing.T) {
	e := newTeamEnv(t)
	e.withOtherProject(t)
	c := e.watcher(t, 16)
	e.srv.teamCommand(c, command{Cmd: "teamWatch", Root: e.otherRoot})
	if raw := <-c.out; typeOf(raw) != "team" {
		t.Fatalf("first = %s", raw)
	}
	ask(e.srv, func() bool {
		if err := e.ws.CloseProject(e.otherRoot); err != nil {
			t.Error(err)
		}
		e.srv.teamAt = time.Time{}
		e.srv.pushTeam()
		return true
	})
	select {
	case raw := <-c.out:
		var gone struct {
			Type, Root, Error string
		}
		if err := json.Unmarshal(raw, &gone); err != nil || gone.Type != "teamGone" || gone.Root != e.otherRoot || !strings.Contains(gone.Error, "no project is open") {
			t.Fatalf("got %s", raw)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the window was not told the project had closed")
	}
	// Once, not on every push.
	ask(e.srv, func() bool { e.srv.teamAt = time.Time{}; e.srv.pushTeam(); return true })
	select {
	case raw := <-c.out:
		t.Fatalf("told again: %s", raw)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestAnUnchangedPictureIsNotBuiltOrEncodedAgain(t *testing.T) {
	e := newTeamEnv(t)
	data := func() []byte {
		type out struct {
			data []byte
			err  error
		}
		r, _ := ask(e.srv, func() out { _, d, err := e.srv.teamData(e.root); return out{d, err} })
		if r.err != nil {
			t.Fatal(r.err)
		}
		return r.data
	}
	first := data()
	// Asking again with nothing changed builds nothing, and the picture is cached
	// as encoded, not marshalled again.
	for i := 0; i < 20; i++ {
		if got := data(); string(got) != string(first) {
			t.Fatal("an unchanged picture came out different")
		}
	}
	a, b := data(), data()
	if &a[0] != &b[0] {
		t.Error("an unchanged picture was encoded again")
	}

	// A roster change shows.
	ask(e.srv, func() bool { e.ws.Pane(e.dev).Sess.SetStatus(session.StatusWorking, ""); return true })
	var m teamMsg
	if err := json.Unmarshal(data(), &m); err != nil {
		t.Fatal(err)
	}
	for _, r := range m.Roster {
		if r.Pane == e.dev && r.Status != "working" {
			t.Errorf("a status change was not in the picture: %+v", r)
		}
	}
	// So does a message.
	e.mustDo(t, command{Cmd: "msgSend", Target: e.dev, Text: "one more"})
	m = teamMsg{}
	if err := json.Unmarshal(data(), &m); err != nil || m.Counts.Messages == 0 {
		t.Errorf("after a message: %d messages, %v", m.Counts.Messages, err)
	}
}

func TestCloseFinishedJudgesEachPaneAgainWhenItIsAsked(t *testing.T) {
	e := newTeamEnv(t)
	e.withOtherProject(t)
	// Idle panes: dev, eyes and boss. Between the window's last picture and the
	// click, dev went back to work, boss was locked and one id is not this
	// project's.
	ask(e.srv, func() bool {
		e.ws.Pane(e.dev).Sess.SetStatus(session.StatusWorking, "")
		e.ws.SetPaneLocked(e.boss, true)
		return true
	})
	res := e.mustDo(t, command{Cmd: "teamClose", Panes: []string{e.dev, e.eyes, e.boss, e.otherAgent, "forged"}})
	if res.Closed != 1 || len(res.Skipped) != 4 {
		t.Fatalf("closed %d, skipped %q", res.Closed, res.Skipped)
	}
	want := []string{"not finished any more", "locked", "not an agent pane of this project", "not an agent pane of this project"}
	for i, w := range want {
		if !strings.Contains(res.Skipped[i], w) {
			t.Errorf("skipped[%d] = %q, want %q", i, res.Skipped[i], w)
		}
	}
	open := func(id string) bool { v, _ := ask(e.srv, func() bool { return e.ws.Pane(id) != nil }); return v }
	if open(e.eyes) || !open(e.dev) || !open(e.boss) || !open(e.otherAgent) {
		t.Errorf("open after: eyes %v dev %v boss %v other %v", open(e.eyes), open(e.dev), open(e.boss), open(e.otherAgent))
	}
	// Once it is idle again it is closed.
	ask(e.srv, func() bool { e.ws.Pane(e.dev).Sess.SetStatus(session.StatusIdle, ""); return true })
	if res := e.mustDo(t, command{Cmd: "teamClose", Panes: []string{e.dev}}); res.Closed != 1 {
		t.Errorf("an idle pane was not closed: %+v", res)
	}
	// Too many at once, and a closed project.
	ids := make([]string, 101)
	if res := e.do(t, command{Cmd: "teamClose", Panes: ids}); res.OK || !strings.Contains(res.Error, "at most") {
		t.Errorf("101 panes = %+v", res)
	}
	if res := e.do(t, command{Cmd: "teamClose", Root: t.TempDir(), Panes: []string{e.boss}}); res.OK || !strings.Contains(res.Error, "no project is open") {
		t.Errorf("a project that is not open = %+v", res)
	}
}

// The command arrives through handleCommand from a full-role remote device, the
// way a phone's would, and is refused there.
func TestAFullRemoteDeviceIsRefusedTheTeamCommandsThroughHandleCommand(t *testing.T) {
	env := newArtifactEnv(t)
	phone, err := dialRemoteControl(env.ts, env.ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer phone.CloseNow()
	root := env.srv.ws.ActiveRoot()
	for _, cmd := range []command{
		{Cmd: "msgSend", Root: root, Target: "worker", Text: "x", Req: "r"},
		{Cmd: "teamWatch", Root: root, Req: "r"},
		{Cmd: "teamClose", Root: root, Panes: []string{"p"}, Req: "r"},
		{Cmd: "msgSeen", Root: root, ID: "p", MsgID: 1, Req: "r"},
	} {
		sendCmd(t, phone, cmd)
		var res teamResultMsg
		readUntil(t, phone, "teamResult", &res)
		if res.OK || !strings.Contains(res.Error, "machine Flockdeck runs on") || res.Op != cmd.Cmd {
			t.Errorf("%s from a full remote device = %+v", cmd.Cmd, res)
		}
	}
}
