package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/proto"
)

// onlyGitOnPath leaves only git's folder on PATH, so that a run does not
// depend on this computer's Claude Code.
func onlyGitOnPath(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("PATH", filepath.Dir(git))
}

func TestDoctorReportsTheProjectsAndHoldsNoSecret(t *testing.T) {
	onlyGitOnPath(t)
	dir, err := state.Dir()
	if err != nil {
		t.Fatal(err)
	}
	multi := gittest.MultiRepo(t)
	gone := filepath.Join(t.TempDir(), "gone")
	config, _ := json.Marshal(map[string]any{
		"projects": []proto.Project{{ID: "a", Name: "multi", Root: multi}, {ID: "b", Name: "gone", Root: gone}},
	})
	const token, credential = "host-token-must-not-show", "relay-credential-must-not-show"
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Remove(filepath.Join(dir, name)) })
	}
	write("config.json", config)
	write("remote.json", []byte(`{"enabled":false,"relay":"https://relay.example","credential":"`+credential+`"}`))
	// Nothing listens there, so the host is not running.
	if err := state.WriteHost(dir, state.HostInfo{Addr: "127.0.0.1:1", Port: 1, Token: token}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(filepath.Join(dir, "host.json")) })

	var out, errOut bytes.Buffer
	if code := run(context.Background(), []string{"doctor", "--json"}, nil, &out, &errOut); code != 1 {
		t.Fatalf("exit %d, want 1 for the missing folder; stderr %s", code, errOut.String())
	}
	text := out.String()
	if strings.Contains(text, token) || strings.Contains(text, credential) {
		t.Fatalf("the report holds a secret:\n%s", text)
	}
	var report proto.DoctorReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, text)
	}
	got := map[string]proto.DoctorCheck{}
	for _, c := range report.Checks {
		got[c.Name] = c
	}
	for name, want := range map[string]proto.DoctorStatus{
		"git":           proto.DoctorOK,
		"Host":          proto.DoctorWarn,
		"Relay":         proto.DoctorOK,
		"Project multi": proto.DoctorOK,
		"Project gone":  proto.DoctorFail,
	} {
		if got[name].Status != want {
			t.Errorf("%s = %+v, want %s", name, got[name], want)
		}
	}
	if !strings.Contains(got["Project multi"].Detail, "a folder of 3 git repositories") {
		t.Errorf("Project multi says %q", got["Project multi"].Detail)
	}
}

func TestDoctorPrintsALineForEachCheck(t *testing.T) {
	onlyGitOnPath(t)
	var out bytes.Buffer
	run(context.Background(), []string{"doctor"}, nil, &out, &bytes.Buffer{})
	for _, name := range []string{"Claude Code:", "git:", "Host:", "Data folder:", "Disk space:", "Start at sign-in:", "Relay:", "Updates:", "Projects:"} {
		if !strings.Contains(out.String(), name) {
			t.Errorf("no %s line in\n%s", name, out.String())
		}
	}
	if code := run(context.Background(), []string{"doctor", "extra"}, nil, &out, &bytes.Buffer{}); code != 2 {
		t.Errorf("an extra argument exited %d, want 2", code)
	}
}
