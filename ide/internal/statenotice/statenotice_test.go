package statenotice

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/proto"
)

// damage writes a file that is not JSON at name under dir and has statefile
// move it aside, as the host does as it starts, and returns where it went.
func damage(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var v any
	_, aside, err := statefile.Recover(path, &v)
	if err != nil {
		t.Fatal(err)
	}
	return aside
}

type served struct {
	owner, watch *apitest.Client
	shown        []string
}

func serve(t *testing.T, dir string, local bool) *served {
	t.Helper()
	srv := api.New(api.Options{})
	s := &served{}
	Register(srv, New(dir), func(context.Context) bool { return local }, func(path string, _ bool) error {
		s.shown = append(s.shown, path)
		return nil
	})
	s.owner = apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	s.watch = apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	return s
}

// Each file moved aside is a notice naming where it is kept and what was lost,
// until it is dismissed, and dismissed it stays so for the next host.
func TestAFileMovedAsideIsANoticeUntilDismissed(t *testing.T) {
	dir := t.TempDir()
	sessions := damage(t, dir, "sessions.json")
	commits := damage(t, dir, "history/commits.json")
	odd := damage(t, dir, "odd.json")
	s := serve(t, dir, true)

	var list proto.StateNoticeList
	if err := s.owner.Call("state.notices", proto.Empty{}, &list); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		sessions: "Your session list was damaged and has been reset.",
		commits:  "The record of which session made each commit was damaged and has been reset.",
		odd:      "A settings file, odd.json, was damaged and has been reset.",
	}
	if len(list.Notices) != len(want) {
		t.Fatalf("got %+v", list.Notices)
	}
	for _, n := range list.Notices {
		if want[n.Path] != n.Message {
			t.Errorf("%s: %q", n.Path, n.Message)
		}
	}

	if err := s.owner.Call("state.dismiss", proto.StateNoticeParams{Path: sessions}, nil); err != nil {
		t.Fatal(err)
	}
	again := serve(t, dir, true)
	if err := again.owner.Call("state.notices", proto.Empty{}, &list); err != nil {
		t.Fatal(err)
	}
	for _, n := range list.Notices {
		if n.Path == sessions {
			t.Error("a dismissed notice came back for the next host")
		}
	}
	if len(list.Notices) != 2 {
		t.Errorf("got %+v", list.Notices)
	}
	if _, err := os.Stat(sessions); err != nil {
		t.Error("dismissing took the kept file away:", err)
	}
}

func TestAWatchDeviceIsNotTold(t *testing.T) {
	dir := t.TempDir()
	aside := damage(t, dir, "sessions.json")
	s := serve(t, dir, true)
	for method, params := range map[string]any{
		"state.notices": proto.Empty{},
		"state.dismiss": proto.StateNoticeParams{Path: aside},
		"state.reveal":  proto.StateNoticeParams{Path: aside},
	} {
		if err := s.watch.Call(method, params, nil); err == nil || err.Code != proto.CodeForbidden {
			t.Errorf("%s from a watch device: %v", method, err)
		}
	}
}

// The folder opens only from this computer, and only on a file moved aside.
func TestRevealOpensOnlyAFileMovedAside(t *testing.T) {
	dir := t.TempDir()
	aside := damage(t, dir, "sessions.json")
	s := serve(t, dir, true)
	if err := s.owner.Call("state.reveal", proto.StateNoticeParams{Path: aside}, nil); err != nil || len(s.shown) != 1 || s.shown[0] != aside {
		t.Fatalf("%v %v", err, s.shown)
	}
	for _, p := range []string{filepath.Join(dir, "keys.json"), filepath.Join(dir, "..", "elsewhere")} {
		if err := s.owner.Call("state.reveal", proto.StateNoticeParams{Path: p}, nil); err == nil || err.Code != proto.CodeNotFound {
			t.Errorf("%s: %v", p, err)
		}
		if err := s.owner.Call("state.dismiss", proto.StateNoticeParams{Path: p}, nil); err == nil || err.Code != proto.CodeNotFound {
			t.Errorf("dismiss %s: %v", p, err)
		}
	}
	away := serve(t, dir, false)
	if err := away.owner.Call("state.reveal", proto.StateNoticeParams{Path: aside}, nil); err == nil || err.Code != proto.CodeForbidden {
		t.Errorf("from a phone: %v", err)
	}
}
