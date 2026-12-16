package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/internal/term"
	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/proto"
)

func command(t *testing.T, stdin string, args ...string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code := run(context.Background(), append([]string{"remote"}, args...), strings.NewReader(stdin), &out, &out)
	return code, out.String()
}

func unmarked(t *testing.T) {
	for _, name := range append([]string{term.Marker, "FLOCKDECK_REMOTE_JOIN"}, claudeMarkers...) {
		t.Setenv(name, "")
	}
}

func TestRemoteCommandsRefuseClaudeAndPipes(t *testing.T) {
	unmarked(t)
	for _, op := range []string{"verify", "delete-account"} {
		if code, out := command(t, "y\n", op); code == 0 || !strings.Contains(out, "terminal") {
			t.Error(op, "with a pipe as input:", out)
		}
	}
	t.Setenv(term.Marker, "1")
	if code, out := command(t, "", "pair"); code == 0 || !strings.Contains(out, "not shown in Flockdeck's terminals") {
		t.Error("pair in an IDE terminal:", out)
	}
	if code, out := command(t, "", "email-pairing", "on"); code == 0 || !strings.Contains(out, "outside Flockdeck") {
		t.Error("email-pairing on in an IDE terminal:", out)
	}
	pointed := [][]string{{"enable", "--relay", "https://relay.example"}, {"enable", "--client-origin", "https://client.example"}}
	for _, args := range pointed {
		if code, out := command(t, "", args...); code == 0 || !strings.Contains(out, "not pointed at a relay") {
			t.Error(args, "in an IDE terminal:", out)
		}
	}
	t.Setenv("FLOCKDECK_REMOTE_JOIN", "ABCD-EFGH")
	if code, out := command(t, "", "enable"); code == 0 || !strings.Contains(out, "not pointed at a relay") {
		t.Error("enable with a join code in an IDE terminal:", out)
	}
	t.Setenv("FLOCKDECK_REMOTE_JOIN", "")
	t.Setenv(term.Marker, "")
	for _, marker := range claudeMarkers {
		t.Setenv(marker, "1")
		for _, args := range append([][]string{{"pair"}, {"verify"}, {"role", "x", "owner"}, {"notices", "--seen"}, {"remove"}, {"delete-account"}, {"email-pairing", "on"}, {"join-code"}}, pointed...) {
			if code, out := command(t, "", args...); code == 0 || !strings.Contains(out, "Claude Code") {
				t.Error(marker, args, out)
			}
		}
		t.Setenv("FLOCKDECK_REMOTE_JOIN", "ABCD-EFGH")
		if code, out := command(t, "", "enable"); code == 0 || !strings.Contains(out, "Claude Code") {
			t.Error(marker, "enable with a join code:", out)
		}
		t.Setenv("FLOCKDECK_REMOTE_JOIN", "")
		t.Setenv(marker, "")
	}
}

func TestRemoteCommandsWithAndWithoutAHost(t *testing.T) {
	unmarked(t)
	if code, out := command(t, "", "list"); code != 0 || !strings.Contains(out, "No paired devices") {
		t.Fatal("with no host:", out)
	}
	if code, out := command(t, "", "enable"); code == 0 || !strings.Contains(out, "flockdeck serve") {
		t.Fatal("enable with no host:", out)
	}

	ctx, cancel := context.WithCancel(context.Background())
	r, w := io.Pipe()
	done := make(chan int, 1)
	go func() { done <- run(ctx, []string{"serve"}, nil, w, io.Discard) }()
	defer func() { cancel(); <-done }()
	if _, err := bufio.NewReader(r).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	if code, out := command(t, "", "list"); code != 0 || !strings.Contains(out, "No paired devices") {
		t.Fatal("through the host:", out)
	}
	if code, out := command(t, "", "revoke", "nobody"); code == 0 {
		t.Fatal(out)
	}

	dir, err := state.Dir()
	if err != nil {
		t.Fatal(err)
	}
	info, err := state.ReadHost(dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, header := range map[string]http.Header{
		"no token":  {},
		"bad token": {"Authorization": {"Bearer x"}},
		"a browser": {"Authorization": {"Bearer " + info.Token}, "Origin": {"http://" + info.Addr}},
	} {
		req, err := http.NewRequest(http.MethodPost, "http://"+info.Addr+trust.ControlPath+"list", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header = header
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Error(name, res.Status)
		}
	}
}

// Pairing by email is on to start with, turned off and on again here, and
// shown; anything but on or off is refused.
func TestRemoteEmailPairing(t *testing.T) {
	unmarked(t)
	for _, step := range []struct{ args, want string }{
		{"", "is on"}, {"off", "is off"}, {"", "is off"}, {"ON", "is on"},
	} {
		args := []string{"email-pairing"}
		if step.args != "" {
			args = append(args, step.args)
		}
		if code, out := command(t, "", args...); code != 0 || !strings.Contains(out, step.want) {
			t.Errorf("%v: %d %q, want %q", args, code, out, step.want)
		}
	}
	if code, out := command(t, "", "email-pairing", "maybe"); code == 0 {
		t.Errorf("maybe: %q", out)
	}
}

func TestDescends(t *testing.T) {
	parents := map[int]int{40: 30, 30: 20, 20: 1, 50: 1, 60: 60}
	if !descends(40, []int{30}, parents) || !descends(30, []int{30}, parents) {
		t.Error("a child of a terminal")
	}
	if descends(50, []int{30}, parents) || descends(60, []int{30}, parents) || descends(os.Getpid(), nil, parents) {
		t.Error("not a child of a terminal")
	}
}

// Making a device paired by email an Owner is where its safety code is
// compared, so, as with verify, a pipe cannot answer that it matches.
func TestRemoteRoleComparesAnEmailDevicesCodeOnlyAtATerminal(t *testing.T) {
	phone := trust.Info{Device: proto.Device{ID: "d1", Name: "phone", Role: proto.RoleWatch, NeedsCode: true,
		SafetyCode: []string{"1", "2", "3", "4", "5", "6", "7", "8"}}, Fingerprint: "fp"}
	for _, terminal := range []bool{false, true} {
		var roles []trust.Request
		var out bytes.Buffer
		c := &remoteCmd{in: bufio.NewReader(strings.NewReader("y\n")), terminal: terminal, out: &out,
			do: func(_ context.Context, op string, q trust.Request) (trust.Reply, error) {
				if op == "role" {
					roles = append(roles, q)
				}
				return trust.Reply{Devices: []trust.Info{phone}}, nil
			}}
		err := c.role(context.Background(), "phone", proto.RoleOwner)
		switch {
		case !terminal && (err == nil || len(roles) != 0 || !strings.Contains(err.Error(), "terminal")):
			t.Errorf("with a pipe: %v, %v", err, roles)
		case terminal && (err != nil || len(roles) != 1 || roles[0].Fingerprint != "fp"):
			t.Errorf("at a terminal: %v, %v", err, roles)
		}
	}
}

// Every kind of notice the host keeps says what happened at the shell.
func TestEveryNoticeSaysWhatHappened(t *testing.T) {
	for _, kind := range []string{trust.NoticePending, trust.NoticeVerified, trust.NoticeRole, trust.NoticeEmail} {
		got := noticeText(trust.Notice{Kind: kind, Device: "Pixel", By: trust.Email}, nil)
		if strings.Contains(got, `"Pixel"  (by`) || strings.Contains(got, `"Pixel" (by`) {
			t.Errorf("%s: %q says nothing of what happened", kind, got)
		}
	}
}

// The check that keeps pairing links out of Flockdeck's terminals reads the
// real process table: this test descends from the process that started it.
// Read as empty, the check passes everything, so it fails here instead.
func TestInTerminalReadsTheProcessTable(t *testing.T) {
	if !inTerminal(func() []int { return []int{os.Getppid()} })(os.Getpid()) {
		t.Fatal("this process was not seen under its parent, so pairing links would be shown in Flockdeck's terminals")
	}
	if inTerminal(func() []int { return nil })(os.Getpid()) {
		t.Fatal("a process was seen under no terminal")
	}
}
