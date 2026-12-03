package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/store"
)

func verifiedLink(t *testing.T, e *sealedEnv) *controlClient {
	t.Helper()
	e.ctlOpen(t, "full")
	for _, c := range e.srv.clientList() {
		if c.enc != nil && !c.limited() {
			return c
		}
	}
	t.Fatal("no verified window")
	return nil
}

// A verified window is not asked about a baton and cannot answer for one, even
// holding a token that was somehow issued to it.
func TestAVerifiedWindowCannotAnswerABatonConfirm(t *testing.T) {
	e, _, _ := actEnv(t)
	link := verifiedLink(t, e)
	link.page = true
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := e.srv.approveElsewhere(ctx, approvalInfo{Asker: "A pane", Dest: "x", Source: "y"})
	if err == nil || !strings.Contains(err.Error(), "no Flockdeck window is open on this machine") {
		t.Fatalf("a verified window was asked: %v", err)
	}
	for name, c := range map[string]*controlClient{
		"verified":      link,
		"forged socket": {remote: true, page: true, deskOrigin: true, out: make(chan []byte, 8), ready: make(chan struct{}, 1)},
	} {
		a := &approval{windows: map[string]*controlClient{"tok-" + name: c}, done: make(chan *controlClient, 1), ack: make(chan bool, 1)}
		a.ack <- true
		pendingApprovals.Lock()
		pendingApprovals.byToken["tok-"+name] = a
		pendingApprovals.Unlock()
		e.srv.approveBaton(c, "tok-"+name)
		if len(a.done) != 0 || a.state != approvalOpen {
			t.Errorf("%s: the baton was allowed", name)
		}
		pendingApprovals.Lock()
		delete(pendingApprovals.byToken, "tok-"+name)
		pendingApprovals.Unlock()
	}
	if e2eLifted["approveBaton"] || keptAtMachine["approveBaton"] == "" {
		t.Error("approveBaton is not kept at the machine")
	}
}

func TestStateChangingCommandsWantAChallenge(t *testing.T) {
	for _, name := range []string{
		"structuredQueueEdit", "structuredQueueRemove", "structuredQueueClear", "structuredNewConversation",
		"structuredShellStop", "structuredShellRemove", "structuredCancel", "structuredExport", "exportTranscript",
		"commentAdd", "commentResolve", "commentReopen", "unapproveMerge", "checkForUpdate", "helperStop", "helperOpen",
	} {
		if !e2eLifted[name] {
			t.Errorf("%s needs no challenge", name)
		}
	}
}

// The install of a window reached through the relay is held to the floor, and to
// its rights again at the moment of staging.
func TestInstallVersionGuard(t *testing.T) {
	e, _, _ := actEnv(t)
	guards := make(chan InstallGuard, 1)
	e.srv.OnInstallVersion = func(_ context.Context, _ string, g InstallGuard) (string, bool) {
		guards <- g
		return "ok", false
	}
	next := func() InstallGuard {
		select {
		case g := <-guards:
			return g
		case <-time.After(10 * time.Second):
			t.Fatal("not installed")
			return InstallGuard{}
		}
	}
	e.srv.installVersion(&controlClient{out: make(chan []byte, 8)}, "v1.0.0")
	if g := next(); g.NoOlder {
		t.Error("the desk is held to the floor")
	}
	link := verifiedLink(t, e)
	e.srv.installVersion(link, "v1.0.0")
	g := next()
	if !g.NoOlder || !g.MayStage() {
		t.Fatalf("NoOlder %v", g.NoOlder)
	}
	e.setControl(t, "full", store.RoleViewer, false, "")
	if g.MayStage() {
		t.Error("a window made a viewer may still stage")
	}
}

// Rights lost between a command being admitted and its acting: nothing is done.
func TestRightsAreLookedAtAgainWhereTheActIs(t *testing.T) {
	e, _, _ := actEnv(t)
	gone := func() *controlClient {
		return &controlClient{remote: true, enc: &controlE2E{}, out: make(chan []byte, 8), ready: make(chan struct{}, 1)}
	}
	refused := func(what string, c *controlClient) {
		t.Helper()
		select {
		case raw := <-c.out:
			if !strings.Contains(string(raw), "Not done") {
				t.Errorf("%s: %s", what, raw)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("%s: no answer", what)
		}
	}

	c := gone()
	changed := false
	e.srv.updatePrefs(c, func(*store.Prefs) bool { changed = true; return true })
	refused("preferences", c)
	if changed {
		t.Error("preferences were changed")
	}

	c = gone()
	e.srv.sendToPane(c, command{Cmd: "paneSend", ID: "x", Text: "x"}, nil)
	refused("paneSend", c)

	c = gone()
	e.srv.msgSend(c, command{Cmd: "msgSend", Target: "x", Text: "x"})
	refused("msgSend", c)

	c = gone()
	e.srv.teamClose(c, command{Cmd: "teamClose"})
	refused("teamClose", c)

	path := filepath.Join(t.TempDir(), "checks.json")
	if err := os.WriteFile(path, []byte(`{"checks":[{"name":"unit","cmd":"go version"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var pins checkPins
	c = gone()
	confirmChecksAt(c, command{Cmd: "confirmChecks"}, path, &pins)
	var shown changesChecksMsg
	raw := <-c.out
	if err := json.Unmarshal(raw, &shown); err != nil || shown.Hash == "" {
		t.Fatalf("the check file was not read: %s", raw)
	}
	c = gone()
	confirmChecksAt(c, command{Cmd: "confirmChecks", Confirm: true, Hash: shown.Hash}, path, &pins)
	refused("confirmChecks", c)
	if pins.get(path) != "" {
		t.Error("the checks were confirmed")
	}
}
