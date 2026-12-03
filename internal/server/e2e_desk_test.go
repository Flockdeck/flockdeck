package server

import (
	"encoding/json"
	"testing"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/internal/store"
)

// Only the encrypted socket with its rights is let off. Whatever else a
// connection claims, it is held to the relay's rules.
func TestLimitedFailsClosed(t *testing.T) {
	for name, c := range map[string]*controlClient{
		"plain relay":          {remote: true, device: "full"},
		"claiming the desk":    {remote: true, device: "full", deskOrigin: true, page: true},
		"encrypted, no gate":   {remote: true, device: "full", enc: &controlE2E{}},
		"encrypted, no access": {remote: true, device: "full", enc: &controlE2E{in: &ptyInput{}}},
		"sealed":               {remote: true, device: "full", sealed: &sealedLink{}},
	} {
		if !c.limited() {
			t.Errorf("%s is not limited", name)
		}
	}
	if (&controlClient{}).limited() {
		t.Error("a window on this machine is limited")
	}
}

// messageOrRefusal sends cmd and reads until the answer: a message of type
// want, or a notice that is an error.
func messageOrRefusal(w *ctlWindow, cmd command, want string) map[string]any {
	w.t.Helper()
	w.send(cmd)
	for {
		kind, frame, err := ctlRead(w.conn)
		if err != nil {
			w.t.Fatalf("%s: waiting for %s: %v", cmd.Cmd, want, err)
		}
		if kind != websocket.MessageBinary {
			w.t.Fatalf("%s: a %v frame", cmd.Cmd, kind)
		}
		_, payload := openFrame(w.t, w.sess, frame)
		var m map[string]any
		if err := json.Unmarshal(payload, &m); err != nil {
			w.t.Fatal(err)
		}
		if m["type"] == want || (m["type"] == "notice" && m["error"] == true) {
			return m
		}
	}
}

// What a window on this machine reads, a verified window reads, without Control
// agents being on for the device.
func TestVerifiedWindowReadsAsTheDeskDoes(t *testing.T) {
	e, _, _ := actEnv(t)
	w, hello := e.ctlOpen(t, "full")
	if hello["remote"] != true {
		t.Errorf("hello.remote = %v", hello["remote"])
	}
	for _, tc := range []struct {
		cmd  command
		want string
	}{
		{command{Cmd: "conversations"}, "conversations"},
		{command{Cmd: "teamSnapshot"}, "team"},
		{command{Cmd: "graphSnapshot"}, "graph"},
		{command{Cmd: "findPane"}, "paneMatches"},
		{command{Cmd: "agents"}, "agents"},
	} {
		if m := messageOrRefusal(w, tc.cmd, tc.want); m["type"] != tc.want {
			t.Errorf("%s: %v", tc.cmd.Cmd, m["text"])
		}
	}
}

// The same commands on the plain socket, with every right in place.
func TestPlainRelaySocketStillReadsNothing(t *testing.T) {
	e, _, _ := actEnv(t)
	e.grantControl(t, "full")
	h := e.ctlHeader("full")
	for name := range remoteTextCommands {
		c := &controlClient{remote: true, deskOrigin: true, page: true, device: "full", out: make(chan []byte, 8), ready: make(chan struct{}, 1)}
		if name != "conversationOpen" && !c.refuseRemoteText(command{Cmd: name}) {
			t.Errorf("%s is let through on the plain socket", name)
		}
	}
	conn := e.ctlDial(t, "/ws/control", h)
	for _, name := range []string{"teamSnapshot", "graphSnapshot", "findPane", "paneInfo", "quit", "restart", "keySet", "installVersion", "remoteReconnect", "paneSend", "permissionAnswer", "promote"} {
		data, _ := json.Marshal(command{Cmd: name, ID: "x", Text: "x", Challenge: "forged", Req: name})
		if err := ctlWrite(conn, websocket.MessageText, data); err != nil {
			t.Fatal(err)
		}
		if n := nextOfType(t, conn, "notice"); n["error"] != true && name != "remoteReconnect" {
			t.Errorf("%s: %v", name, n)
		}
	}
}

// A remote device cannot give itself, or another, more than it has, nor change
// how this machine is reached.
func TestVerifiedWindowCannotChangeWhoReachesTheMachine(t *testing.T) {
	e, _, _ := actEnv(t)
	records := func() string {
		data, _ := json.Marshal([]store.DeviceAccess{e.srv.deviceAccess("full"), e.srv.deviceAccess("fresh"), e.srv.deviceAccess("viewer")})
		return string(data)
	}
	before := records()
	w, _ := e.ctlOpen(t, "full")
	for name := range keptAtMachine {
		c := &controlClient{remote: true, page: true, device: "full", enc: &controlE2E{}}
		if c.liftsRelayRefusal(name) || e2eLifted[name] {
			t.Errorf("%s is lifted", name)
		}
		cmd := command{Cmd: name, ID: "fresh", Kind: "full", On: true, Confirmed: true, Force: true, Name: "x"}
		w.send(cmd)
	}
	// All were handled once this later command is answered.
	w.send(command{Cmd: "agents"})
	w.readType("agents")
	if after := records(); after != before {
		t.Errorf("device records changed:\n%s\n%s", before, after)
	}
}

// Every command that acts wants a challenge.
func TestDeskActsWantAChallenge(t *testing.T) {
	e, _, _ := actEnv(t)
	w, _ := e.ctlOpen(t, "full")
	for _, name := range deskActs {
		if !e2eLifted[name] {
			t.Errorf("%s is not challenged", name)
		}
		w.send(command{Cmd: name, ID: "x", Text: "x"})
		w.refusedWith(e2eStale)
	}
}

// A viewer is not let onto the socket at all (TestControlE2ERefusesWhoeverItShould),
// and a device made a viewer while connected loses it.
func TestVerifiedWindowMadeAViewerIsLimited(t *testing.T) {
	e, _, _ := actEnv(t)
	e.ctlOpen(t, "full")
	var link *controlClient
	for _, c := range e.srv.clientList() {
		if c.enc != nil {
			link = c
		}
	}
	if link == nil || link.limited() {
		t.Fatal("no verified window")
	}
	e.setControl(t, "full", store.RoleViewer, false, "")
	if !link.limited() {
		t.Error("a viewer is not limited")
	}
}

// A verified window renames a pane and saves the goal tabs and the layout. The
// plain socket still cannot save the tab names.
func TestVerifiedWindowSavesNamesAndLayout(t *testing.T) {
	e, _, _ := actEnv(t)
	look := func() (label, tabs, drawer string) {
		done := make(chan struct{})
		e.srv.do(func() {
			defer close(done)
			if p := e.srv.ws.Pane(e.srv.ws.AllPaneDetails()[0].ID); p != nil {
				label = p.Label
			}
			tabs, drawer = string(e.srv.prefs.UI["tabs.names"]), string(e.srv.prefs.UI["drawerW"])
		})
		<-done
		return
	}
	var pane string
	done := make(chan struct{})
	e.srv.do(func() { pane = e.srv.ws.AllPaneDetails()[0].ID; close(done) })
	<-done

	w, _ := e.ctlOpen(t, "full")
	w.send(command{Cmd: "uiPrefs", UI: map[string]json.RawMessage{"tabs.names": json.RawMessage(`{"a":"b"}`), "drawerW": json.RawMessage(`400`)}})
	w.send(command{Cmd: "paneName", ID: pane, Text: "renamed from afar"})
	sealedWaitFor(t, "the name and the layout", func() bool {
		label, tabs, drawer := look()
		return label == "renamed from afar" && tabs != "" && drawer == "400"
	})

	conn := e.ctlDial(t, "/ws/control", e.ctlHeader("full"))
	data, _ := json.Marshal(command{Cmd: "uiPrefs", UI: map[string]json.RawMessage{"tabs.names": json.RawMessage(`{"a":"forged"}`)}})
	if err := ctlWrite(conn, websocket.MessageText, data); err != nil {
		t.Fatal(err)
	}
	for n := nextOfType(t, conn, "notice"); n["text"] != uiDeskOnly; n = nextOfType(t, conn, "notice") {
	}
	if _, tabs, _ := look(); tabs != `{"a":"b"}` {
		t.Errorf("tabs.names = %s", tabs)
	}
}
