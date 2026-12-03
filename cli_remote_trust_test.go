package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/internal/server"
)

const (
	trustSelf  = 500
	trustShell = 400
	trustDeck  = 100
)

// trustHarness drives the commands with a fake instance, and keeps what it was
// asked. The caller is a shell Flockdeck did not start unless a test says
// otherwise.
type trustHarness struct {
	env     map[string]string
	parents map[int]int
	asked   []server.TrustRequest
	down    bool
	answer  string
}

func newTrustHarness() *trustHarness {
	return &trustHarness{env: map[string]string{}, parents: map[int]int{trustSelf: trustShell, trustShell: 1, trustDeck: 1}, answer: "yes"}
}

func (h *trustHarness) link() *trustLink {
	return &trustLink{
		getenv:  func(k string) string { return h.env[k] },
		pid:     trustSelf,
		parents: func() map[int]int { return h.parents },
		instance: func() (int, trustAsk, error) {
			if h.down {
				return 0, nil, nil
			}
			return trustDeck, func(req server.TrustRequest) (server.TrustReply, error) {
				h.asked = append(h.asked, req)
				return server.TrustReply{Message: "done", Devices: []server.TrustDevice{{ID: "d1", Name: "phone", Code: "11111 22222", Role: "full"}}}, nil
			}, nil
		},
	}
}

func (h *trustHarness) run(terminal bool, args ...string) (string, error) {
	var out bytes.Buffer
	rio := remoteIO{out: &out, trust: h.link()}
	if terminal {
		rio.typed = func(string) string { return h.answer }
		rio.confirm = func(string) bool { return h.answer == "yes" }
	}
	err := remoteCmd(args, rio)
	return out.String(), err
}

var trustCommands = [][]string{
	{"verify", "phone"},
	{"verify", "phone", "-code", "11111 22222"},
	{"unverify", "phone"},
	{"role", "phone", "full", "-yes"},
	{"role", "phone", "viewer"},
	{"control", "phone", "on"},
	{"control", "phone", "off"},
}

// The property that matters most: from inside a pane, or from anything a pane
// started, nothing reaches the instance.
func TestTrustCommandsAreRefusedFromInsideAPane(t *testing.T) {
	cases := map[string]func(*trustHarness){
		"FLOCKDECK_PANE":  func(h *trustHarness) { h.env["FLOCKDECK_PANE"] = "p1" },
		"FLOCKDECK_TOKEN": func(h *trustHarness) { h.env["FLOCKDECK_TOKEN"] = "t" },
		"FLOCKDECK_API":   func(h *trustHarness) { h.env["FLOCKDECK_API"] = "http://127.0.0.1:1" },
		// The variables unset, but Flockdeck is still an ancestor.
		"variables removed":       func(h *trustHarness) { h.parents[trustShell] = trustDeck },
		"deep below an agent":     func(h *trustHarness) { h.parents[trustShell], h.parents[300], h.parents[200] = 300, 200, trustDeck },
		"unreadable process list": func(h *trustHarness) { h.parents = nil },
	}
	for name, set := range cases {
		for _, args := range trustCommands {
			h := newTrustHarness()
			set(h)
			out, err := h.run(true, args...)
			if err == nil || len(h.asked) != 0 {
				t.Errorf("%s: %v went ahead: err %v, asked %v\n%s", name, args, err, h.asked, out)
			}
		}
		// `remote devices` shows such a caller no safety code either.
		h := newTrustHarness()
		set(h)
		var out bytes.Buffer
		printTrust(remoteIO{out: &out, trust: h.link()})
		if len(h.asked) != 0 || !strings.Contains(out.String(), "not shown") {
			t.Errorf("%s: devices asked %v and printed %q", name, h.asked, out.String())
		}
	}
}

// The real process table finds an ancestor of this test, and not a stranger.
func TestTheRealProcessTableShowsAnAncestor(t *testing.T) {
	l := &trustLink{pid: os.Getpid(), parents: processParents}
	if err := l.startedBy(os.Getppid()); err == nil || err.Error() != refusedInPane {
		t.Errorf("the parent process was not found to be an ancestor: %v", err)
	}
	if err := l.startedBy(1 << 30); err != nil {
		t.Errorf("a process that is no ancestor: %v", err)
	}
}

func TestVerifyNeedsTheCodeToBeConfirmed(t *testing.T) {
	last := func(h *trustHarness) server.TrustRequest { return h.asked[len(h.asked)-1] }

	h := newTrustHarness()
	out, err := h.run(true, "verify", "phone")
	if err != nil || !strings.Contains(out, "11111 22222") || last(h).Op != server.TrustVerify || last(h).Code != "11111 22222" || last(h).Device != "d1" {
		t.Errorf("confirmed: %v, %+v\n%s", err, h.asked, out)
	}
	for _, answer := range []string{"", "y", "no"} {
		h = newTrustHarness()
		h.answer = answer
		if _, err := h.run(true, "verify", "phone"); err == nil || last(h).Op != server.TrustList {
			t.Errorf("answer %q verified: %v, %+v", answer, err, h.asked)
		}
	}
	h = newTrustHarness()
	if _, err := h.run(false, "verify", "phone"); err == nil || last(h).Op != server.TrustList {
		t.Errorf("no terminal and no -code verified: %v", err)
	}
	// With -code it is the operator's code that goes to the instance, which
	// refuses one that does not match; the host's own is never put in its place.
	h = newTrustHarness()
	if _, err := h.run(false, "verify", "-code", "99999", "phone"); err != nil || last(h).Code != "99999" {
		t.Errorf("-code: %v, %+v", err, h.asked)
	}
}

func TestControlOnNeedsATypedYes(t *testing.T) {
	h := newTrustHarness()
	if _, err := h.run(false, "control", "phone", "on"); err == nil || len(h.asked) != 1 {
		t.Errorf("without a terminal: %v, %+v", err, h.asked)
	}
	h = newTrustHarness()
	h.answer = "no"
	if _, err := h.run(true, "control", "phone", "on"); err == nil || len(h.asked) != 1 {
		t.Errorf("answered no: %v, %+v", err, h.asked)
	}
	h = newTrustHarness()
	out, err := h.run(true, "control", "phone", "on")
	if err != nil || !strings.Contains(out, server.ControlAckText) || len(h.asked) != 2 || !h.asked[1].On || !h.asked[1].Confirmed {
		t.Errorf("answered yes: %v, %+v\n%s", err, h.asked, out)
	}
	h = newTrustHarness()
	h.down = true
	if _, err := h.run(true, "control", "phone", "off"); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Errorf("nothing running: %v", err)
	}
}
