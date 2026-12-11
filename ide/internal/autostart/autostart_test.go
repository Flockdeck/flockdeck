package autostart

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

// fakeValues is a registry key in memory. fail, when set, is what Set returns.
type fakeValues struct {
	m    map[string]string
	fail error
}

func (f *fakeValues) Get(name string) (string, bool, error) {
	v, ok := f.m[name]
	return v, ok, nil
}

func (f *fakeValues) Set(name, value string) error {
	if f.fail != nil {
		return f.fail
	}
	if f.m == nil {
		f.m = map[string]string{}
	}
	f.m[name] = value
	return nil
}

func (f *fakeValues) Delete(name string) error {
	delete(f.m, name)
	return nil
}

var appCommand = Command{Program: `C:\Program Files\Flockdeck\flockdeck-app.exe`, Args: []string{"--background"}}

func on(t *testing.T, a *Autostart) bool {
	t.Helper()
	got, err := a.On()
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// The first start turns starting at sign-in on, and only the first: once it is
// turned off, later starts leave it off.
func TestTheFirstStartTurnsItOnOnce(t *testing.T) {
	key := &fakeValues{}
	choices := InStateDir(t.TempDir())
	a := New(RunKey{Key: key}, choices, appCommand)
	if on(t, a) {
		t.Fatal("on before the first start")
	}
	if err := a.FirstStart(); err != nil {
		t.Fatal(err)
	}
	if got := key.m["Flockdeck"]; got != `"C:\Program Files\Flockdeck\flockdeck-app.exe" --background` {
		t.Fatalf("the Run key holds %q", got)
	}
	if err := a.Set(false); err != nil {
		t.Fatal(err)
	}
	next := New(RunKey{Key: key}, choices, appCommand)
	if err := next.FirstStart(); err != nil {
		t.Fatal(err)
	}
	if on(t, next) {
		t.Error("a later start turned it on again")
	}
}

// A first start that could not add the entry tries again at the next start.
func TestAFailedFirstStartIsTriedAgain(t *testing.T) {
	key := &fakeValues{fail: errors.New("access denied")}
	choices := InStateDir(t.TempDir())
	if err := New(RunKey{Key: key}, choices, appCommand).FirstStart(); err == nil {
		t.Fatal("no error from a failed add")
	}
	key.fail = nil
	a := New(RunKey{Key: key}, choices, appCommand)
	if err := a.FirstStart(); err != nil {
		t.Fatal(err)
	}
	if !on(t, a) {
		t.Error("the next start did not turn it on")
	}
}

// Only a call from this computer turns starting at sign-in on; any owner may
// turn it off. Each change is recorded.
func TestOnlyThisComputerTurnsItOn(t *testing.T) {
	key := &fakeValues{}
	local := false
	var recorded []string
	h := handlers(New(RunKey{Key: key}, InStateDir(t.TempDir()), appCommand),
		func(context.Context) bool { return local },
		func(_ context.Context, action, _ string) { recorded = append(recorded, action) })
	call := func(method, params string) (proto.Autostart, error) {
		got, err := h[method](context.Background(), nil, json.RawMessage(params))
		s, _ := got.(proto.Autostart)
		return s, err
	}

	var coded *proto.Error
	if _, err := call("host.setAutostart", `{"on":true}`); !errors.As(err, &coded) || coded.Code != proto.CodeForbidden || len(key.m) != 0 {
		t.Fatal("a device turned it on:", err)
	}
	local = true
	if s, err := call("host.setAutostart", `{"on":true}`); err != nil || !s.On || !s.Local {
		t.Fatal(s, err)
	}
	local = false
	if s, err := call("host.setAutostart", `{"on":false}`); err != nil || s.On || s.Local {
		t.Fatal(s, err)
	}
	if s, err := call("host.autostart", `{}`); err != nil || s.On {
		t.Fatal(s, err)
	}
	if len(recorded) != 2 || recorded[0] != "autostart_on" || recorded[1] != "autostart_off" {
		t.Errorf("recorded %v", recorded)
	}
}

// A damaged choice file is an error, not a choice made.
func TestADamagedChoiceIsAnError(t *testing.T) {
	choices := InStateDir(t.TempDir())
	if err := os.WriteFile(choices.Path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	key := &fakeValues{}
	if err := New(RunKey{Key: key}, choices, appCommand).FirstStart(); err == nil || len(key.m) != 0 {
		t.Errorf("FirstStart = %v with %v", err, key.m)
	}
	if filepath.Base(choices.Path) != "autostart.json" {
		t.Error(choices.Path)
	}
}

// Uninstalling on Windows removes the Run key value the host added, so
// nothing tries to start a removed program at sign-in.
func TestTheUninstallerRemovesTheRunValue(t *testing.T) {
	nsi, err := os.ReadFile(filepath.Join("..", "..", "build", "windows", "installer.nsi"))
	if err != nil {
		t.Fatal(err)
	}
	want := `DeleteRegValue HKCU "` + runPath + `" "` + runValue + `"`
	if !strings.Contains(string(nsi), want) {
		t.Errorf("the uninstaller lacks %s", want)
	}
}
