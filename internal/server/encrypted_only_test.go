package server

import (
	"encoding/json"
	"testing"

	"github.com/coder/websocket"
)

// encryptedProbe is one of an encryptedOnly command, aimed at something real so
// that it would change it if it ran.
func encryptedProbe(name, repo, pane string) command {
	if name == "worktreeRemove" {
		// A path of its own would be answered for the folder, before the rest.
		repo = ""
	}
	return command{Cmd: name, ID: pane, Path: repo, Root: repo, Kind: "on", Text: "probe", Size: 99,
		AutoReview: true, Force: true, GHTitle: "probe", GHBody: "probe"}
}

// The relay can write anything on /ws/control, whatever headers it claims for
// the window. None of these may run from there.
func TestPlainRelaySocketRefusesWhatOnlyTheEncryptedOnesCarry(t *testing.T) {
	e, _, repo := actEnv(t)
	e.grantControl(t, "full")
	// What the workspace goroutine sees, once it has done what was queued.
	look := func() (panes []string, auto, def bool) {
		done := make(chan struct{})
		e.srv.do(func() {
			defer close(done)
			for _, d := range e.srv.ws.AllPaneDetails() {
				panes = append(panes, d.ID)
				if p := e.srv.ws.Pane(d.ID); p != nil && p.AutoReview {
					auto = true
				}
			}
			def = e.srv.prefs.AutoReviewDefault
		})
		<-done
		return panes, auto, def
	}
	panes, _, _ := look()
	if len(panes) == 0 {
		t.Fatal("no pane to aim at")
	}
	for _, origin := range []string{"", "desk"} {
		h := e.ctlHeader("full")
		h.Set("Flockdeck-Remote-Origin", origin)
		conn := e.ctlDial(t, "/ws/control", h)
		w := &plainWindow{t: t, conn: conn}
		for name := range encryptedOnly {
			cmd := encryptedProbe(name, repo, panes[0])
			cmd.Req, cmd.Challenge = name, "forged"
			w.send(cmd)
			w.refused(name)
		}
		conn.Close(websocket.StatusNormalClosure, "")
	}
	after, auto, def := look()
	if len(after) != len(panes) {
		t.Errorf("panes: %d, was %d", len(after), len(panes))
	}
	if auto || def {
		t.Error("auto-approve was switched on")
	}
}

// plainWindow is a relay window on /ws/control, in clear.
type plainWindow struct {
	t    *testing.T
	conn *websocket.Conn
}

func (w *plainWindow) send(cmd command) {
	w.t.Helper()
	data, err := json.Marshal(cmd)
	if err == nil {
		err = ctlWrite(w.conn, websocket.MessageText, data)
	}
	if err != nil {
		w.t.Fatal(err)
	}
}

// refused waits for needsEncrypted in answer to req.
func (w *plainWindow) refused(req string) {
	w.t.Helper()
	for {
		_, data, err := ctlRead(w.conn)
		if err != nil {
			w.t.Fatalf("%s: %v", req, err)
		}
		var m noticeMsg
		if json.Unmarshal(data, &m) == nil && m.Type == "notice" && m.Req == req {
			if m.Text != needsEncrypted {
				w.t.Fatalf("%s was answered %q", req, m.Text)
			}
			return
		}
	}
}

// Every one of them, on the encrypted socket, wants a challenge and the rights.
func TestEncryptedOnlyCommandsWantChallengeAndRights(t *testing.T) {
	e, f, repo := actEnv(t)
	w, _ := e.ctlOpen(t, "full")
	answered := func(cmd command, want string) {
		t.Helper()
		cmd.Req = cmd.Cmd
		w.send(cmd)
		for {
			m := w.readType("notice")
			if m["req"] != cmd.Cmd {
				continue
			}
			if m["text"] != want {
				t.Errorf("%s: %v", cmd.Cmd, m["text"])
			}
			return
		}
	}
	for name := range encryptedOnly {
		answered(encryptedProbe(name, repo, "none"), e2eStale)
	}
	f.down.Store(true)
	for name := range encryptedOnly {
		cmd := encryptedProbe(name, repo, "none")
		cmd.Challenge = w.challenge()
		if name == "worktreeRemove" {
			// Refused for its folder first, without the rights.
			w.send(cmd)
			w.refusedWith(remotePathsDeskOnly)
			continue
		}
		answered(cmd, e2eNotAllowed)
	}
}

// The phone's sealed socket names only what it had before.
func TestSealedSocketNamesNoEncryptedOnlyCommand(t *testing.T) {
	for name := range encryptedOnly {
		if sealedCommands[name] != "" && name != "resumeConversation" {
			t.Errorf("%s is on the sealed socket", name)
		}
	}
}

// With the rights and a challenge they run.
func TestEncryptedSocketRunsWhatThePlainOneLost(t *testing.T) {
	e, _, _ := actEnv(t)
	w, _ := e.ctlOpen(t, "full")
	panes := func() (ids []string) {
		done := make(chan struct{})
		e.srv.do(func() {
			defer close(done)
			for _, d := range e.srv.ws.AllPaneDetails() {
				ids = append(ids, d.ID)
			}
		})
		<-done
		return ids
	}
	first := panes()[0]
	w.send(command{Cmd: "newTab", Kind: "shell", Challenge: w.challenge()})
	sealedWaitFor(t, "a second pane", func() bool { return len(panes()) == 2 })
	w.send(command{Cmd: "closePane", ID: first, Challenge: w.challenge()})
	sealedWaitFor(t, "the first to close", func() bool { return len(panes()) == 1 })
	w.send(command{Cmd: "autoReviewDefault", Kind: "on", Challenge: w.challenge()})
	sealedWaitFor(t, "the default", func() bool {
		var on bool
		done := make(chan struct{})
		e.srv.do(func() { on = e.srv.prefs.AutoReviewDefault; close(done) })
		<-done
		return on
	})
}
