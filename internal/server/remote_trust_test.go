package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/internal/remote"
	"github.com/jmwri/flockdeck/internal/store"
)

func trustCall(e *approveEnv, req TrustRequest) (TrustReply, error) {
	return RequestRemoteTrust("http://"+e.srv.Addr(), e.srv.Token(), req)
}

func TestTrustEndpointNeedsTheWindowTokenOnLoopback(t *testing.T) {
	e := newApproveEnv(t)
	base := "http://" + e.srv.Addr() + "/remote/trust"
	body := `{"op":"role","device":"d1","role":"viewer"}`
	try := func(name, method, url, origin string) {
		req, err := http.NewRequest(method, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode < 300 {
			t.Errorf("%s answered %d", name, resp.StatusCode)
		}
	}
	try("through the relay", http.MethodPost, e.ts.URL+"/remote/trust?t="+e.srv.Token(), "")
	try("no token", http.MethodPost, base, "")
	// A pane holds the hook server's token, not this one.
	try("another token", http.MethodPost, base+"?t=0123456789abcdef0123456789abcdef", "")
	try("a GET", http.MethodGet, base+"?t="+e.srv.Token(), "")
	try("a browser", http.MethodPost, base+"?t="+e.srv.Token(), "http://"+e.srv.Addr())
	if e.srv.deviceAccess("d1").EffectiveRole() != store.RoleFull {
		t.Error("a refused request changed the role")
	}
}

func TestTrustChangesReachTheRunningInstanceAndAreRecorded(t *testing.T) {
	e := newApproveEnv(t)
	desk := dialControl(t, e.srv)

	reply, err := trustCall(e, TrustRequest{Op: TrustList})
	if err != nil || len(reply.Devices) != 2 || reply.Devices[0].Control {
		t.Fatalf("list = %+v, %v", reply, err)
	}
	refuse := func(why string, req TrustRequest) {
		t.Helper()
		if _, err := trustCall(e, req); err == nil {
			t.Error(why)
		}
	}
	must := func(req TrustRequest) {
		t.Helper()
		if _, err := trustCall(e, req); err != nil {
			t.Fatalf("%+v: %v", req, err)
		}
	}
	controlOn := func(device string) TrustRequest {
		return TrustRequest{Op: TrustControl, Device: device, On: true, Confirmed: true}
	}
	refuse("control went on without the wording being agreed to", TrustRequest{Op: TrustControl, Device: "d1", On: true})
	refuse("an unverified device was given control", controlOn("d2"))
	refuse("a device that is not paired was given control", controlOn("d9"))
	must(controlOn("d1"))
	if !e.srv.mayControlWithKey("d1", []byte{1, 2, 3}) {
		t.Fatal("the running instance does not let d1 control")
	}
	var note noticeMsg
	for !strings.Contains(note.Text, "command line") {
		readUntil(t, desk, "notice", &note)
	}

	must(TrustRequest{Op: TrustRole, Device: "d1", Role: "viewer"})
	if a := e.srv.deviceAccess("d1"); a.EffectiveRole() != store.RoleViewer || a.Control {
		t.Errorf("after viewer: %+v", a)
	}
	refuse("a viewer was given control", controlOn("d1"))
	must(TrustRequest{Op: TrustRole, Device: "d1", Role: "full"})

	must(TrustRequest{Op: TrustVerify, Device: "d2", Origin: "usual", Code: "12345"})
	e.fake.verifyRemote.mu.Lock()
	got := append([]string(nil), e.fake.verifies...)
	e.fake.verifyErr = remote.ErrFingerprintMismatch
	e.fake.verifyRemote.mu.Unlock()
	if len(got) != 1 || got[0] != "d2/0/12345" {
		t.Errorf("verifies = %v", got)
	}
	refuse("a code that does not match was accepted", TrustRequest{Op: TrustVerify, Device: "d2", Origin: "usual", Code: "1"})

	must(controlOn("d1"))
	must(TrustRequest{Op: TrustUnverify, Device: "d1", Origin: "usual"})
	if _, ok := ask(e.srv, func() bool { return true }); !ok {
		t.Fatal("closed")
	}
	if e.srv.deviceAccess("d1").Control {
		t.Error("unverify left control on")
	}

	dir, err := store.Dir()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, approvalAuditFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range []string{"shell-device-verified", "shell-device-unverified", "shell-device-role", "shell-device-control-on"} {
		if !strings.Contains(string(data), event) {
			t.Errorf("the audit log has no %s", event)
		}
	}
}

func trustAudit(t *testing.T) string {
	t.Helper()
	dir, err := store.Dir()
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, approvalAuditFile))
	return string(data)
}

// A narrowing change is in force even when it cannot be saved, so it is
// recorded and the desk told, though the command is answered with an error.
func TestTrustChangeThatCannotBeSavedIsStillRecorded(t *testing.T) {
	for _, tc := range []struct {
		event string
		req   TrustRequest
	}{
		{"shell-device-role", TrustRequest{Op: TrustRole, Device: "d1", Role: "viewer"}},
		{"shell-device-control-off", TrustRequest{Op: TrustControl, Device: "d1"}},
	} {
		t.Run(tc.event, func(t *testing.T) {
			e := newApproveEnv(t)
			if _, err := trustCall(e, TrustRequest{Op: TrustControl, Device: "d1", On: true, Confirmed: true}); err != nil {
				t.Fatal(err)
			}
			desk := dialControl(t, e.srv)
			nextHello(t, desk)
			breakPrefsFile(t)
			_, err := trustCall(e, tc.req)
			if err == nil || !strings.Contains(err.Error(), "could not be saved") {
				t.Fatalf("err = %v, want applied but not saved", err)
			}
			if !strings.Contains(trustAudit(t), tc.event) {
				t.Errorf("the audit log has no %s", tc.event)
			}
			var note noticeMsg
			for !strings.Contains(note.Text, "command line") {
				readUntil(t, desk, "notice", &note)
			}
		})
	}
}

// A change already queued takes effect after its request is given up on.
func TestTrustChangeIsRecordedWhenTheRequestIsCancelled(t *testing.T) {
	e := newApproveEnv(t)
	desk := dialControl(t, e.srv)
	nextHello(t, desk)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = e.srv.trustChange(ctx, TrustRequest{Op: TrustRole, Device: "d1", Role: "viewer"})
	var note noticeMsg
	for !strings.Contains(note.Text, "command line") {
		readUntil(t, desk, "notice", &note)
	}
	if !strings.Contains(trustAudit(t), "shell-device-role") {
		t.Error("the audit log has no shell-device-role")
	}
}
