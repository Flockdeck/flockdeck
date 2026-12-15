package autostart

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/state"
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

// fakeApprovals is Task Manager's StartupApproved\Run key in memory.
type fakeApprovals struct{ m map[string][]byte }

func (f *fakeApprovals) Get(name string) ([]byte, bool, error) {
	v, ok := f.m[name]
	return v, ok, nil
}

func (f *fakeApprovals) Delete(name string) error {
	delete(f.m, name)
	return nil
}

// runKey is the Run key key, which Task Manager has never turned off.
func runKey(key *fakeValues) RunKey { return RunKey{Key: key, Approved: &fakeApprovals{}} }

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
	a := New(runKey(key), choices, appCommand)
	if on(t, a) {
		t.Fatal("on before the first start")
	}
	if err := a.Started(); err != nil {
		t.Fatal(err)
	}
	if got := key.m["Flockdeck"]; got != `"C:\Program Files\Flockdeck\flockdeck-app.exe" --background` {
		t.Fatalf("the Run key holds %q", got)
	}
	if err := a.Set(false); err != nil {
		t.Fatal(err)
	}
	next := New(runKey(key), choices, appCommand)
	if err := next.Started(); err != nil {
		t.Fatal(err)
	}
	if on(t, next) {
		t.Error("a later start turned it on again")
	}
}

// Once it is on, each start points the entry at the program now starting, so
// that it follows a copy moved after its first start (run from Downloads,
// then put in place) instead of starting nothing at every sign-in. A start
// with the entry already right writes nothing, and one after it was turned
// off leaves it off.
func TestAStartPointsTheEntryAtAMovedProgram(t *testing.T) {
	key := &fakeValues{}
	choices := InStateDir(t.TempDir())
	downloads := Command{Program: `C:\Users\Zoë\Downloads\flockdeck_v1.0.12_windows_amd64\flockdeck-app.exe`, Args: []string{"--background"}}
	if err := New(runKey(key), choices, downloads).Started(); err != nil {
		t.Fatal(err)
	}
	moved := New(runKey(key), choices, appCommand)
	if err := moved.Started(); err != nil {
		t.Fatal(err)
	}
	if got := key.m["Flockdeck"]; got != `"C:\Program Files\Flockdeck\flockdeck-app.exe" --background` {
		t.Fatalf("after the move the Run key holds %q", got)
	}
	key.fail = errors.New("written again")
	if err := moved.Started(); err != nil {
		t.Fatal("a start with the entry already right wrote it again:", err)
	}
	key.fail = nil
	if err := moved.Set(false); err != nil {
		t.Fatal(err)
	}
	if err := New(runKey(key), choices, downloads).Started(); err != nil {
		t.Fatal(err)
	}
	if on(t, moved) {
		t.Error("a start from elsewhere turned it on again")
	}
}

// Turned off in Task Manager's Startup apps, the Run value stays but Windows
// does not start it, so the setting reads as off and a start leaves it so.
// Turning it on here turns it back on in Task Manager too; turning it off
// leaves nothing of Flockdeck's behind.
func TestTaskManagerTurnsItOff(t *testing.T) {
	for first, off := range map[byte]bool{2: false, 6: false, 3: true, 7: true} {
		key := &fakeValues{}
		approved := &fakeApprovals{}
		a := New(RunKey{Key: key, Approved: approved}, InStateDir(t.TempDir()), appCommand)
		if err := a.Started(); err != nil {
			t.Fatal(err)
		}
		state := append([]byte{first}, make([]byte, 11)...)
		approved.m = map[string][]byte{"Flockdeck": state}
		if got := on(t, a); got == off {
			t.Errorf("with Task Manager's state %d, on = %v", first, got)
		}
		if err := a.Started(); err != nil || !bytes.Equal(approved.m["Flockdeck"], state) {
			t.Errorf("a start changed Task Manager's state %d: %v, %v", first, approved.m, err)
		}
		if err := a.Set(true); err != nil || !on(t, a) {
			t.Errorf("turning it on with Task Manager's state %d: %v, on %v", first, err, on(t, a))
		}
		approved.m["Flockdeck"] = state
		if err := a.Set(false); err != nil || len(key.m) != 0 || len(approved.m) != 0 {
			t.Errorf("turning it off left %v and %v: %v", key.m, approved.m, err)
		}
	}
}

// A first start that could not add the entry tries again at the next start.
func TestAFailedFirstStartIsTriedAgain(t *testing.T) {
	key := &fakeValues{fail: errors.New("access denied")}
	choices := InStateDir(t.TempDir())
	if err := New(runKey(key), choices, appCommand).Started(); err == nil {
		t.Fatal("no error from a failed add")
	}
	key.fail = nil
	a := New(runKey(key), choices, appCommand)
	if err := a.Started(); err != nil {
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
	h := handlers(New(runKey(key), InStateDir(t.TempDir()), appCommand),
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
	if err := New(runKey(key), choices, appCommand).Started(); err == nil || len(key.m) != 0 {
		t.Errorf("Started = %v with %v", err, key.m)
	}
	if filepath.Base(choices.Path) != "autostart.json" {
		t.Error(choices.Path)
	}
}

// Uninstalling on Windows removes the Run key value the host added, and Task
// Manager's state for it, so nothing tries to start a removed program at
// sign-in. Where it was on, the uninstaller forgets the choice too, before
// removing the value, so that a reinstall turns it on again as a first install
// does; one the user turned off stays off.
func TestTheUninstallerRemovesTheRunValue(t *testing.T) {
	nsi, err := os.ReadFile(filepath.Join("..", "..", "build", "windows", "installer.nsi"))
	if err != nil {
		t.Fatal(err)
	}
	choice := `Delete "$APPDATA\` + state.DirName + `\` + filepath.Base(InStateDir("").Path) + `"`
	steps := []string{
		`ReadRegStr $0 HKCU "` + runPath + `" "` + runValue + `"`,
		`StrCmp $0 "" +2`,
		choice,
		`DeleteRegValue HKCU "` + runPath + `" "` + runValue + `"`,
		`DeleteRegValue HKCU "` + approvedPath + `" "` + runValue + `"`,
	}
	at := 0
	for _, want := range steps {
		i := strings.Index(string(nsi[at:]), want)
		if i < 0 {
			t.Fatalf("the uninstaller lacks, in this order: %q", steps)
		}
		at += i + len(want)
	}
}

// A program run from the temporary folder, a build being tried, neither
// turns starting at sign-in on nor takes the entry from the installed one.
func TestAProgramInTheTempFolderLeavesSignInAlone(t *testing.T) {
	key := &fakeValues{}
	choices := InStateDir(t.TempDir())
	tried := Command{Program: filepath.Join(t.TempDir(), "flockdeck-app.exe"), Args: []string{"--background"}}
	if err := New(runKey(key), choices, tried).Started(); err != nil {
		t.Fatal(err)
	}
	if len(key.m) != 0 {
		t.Fatalf("a program in the temporary folder was added: %v", key.m)
	}
	if err := New(runKey(key), choices, appCommand).Started(); err != nil {
		t.Fatal(err)
	}
	if err := New(runKey(key), choices, tried).Started(); err != nil {
		t.Fatal(err)
	}
	if got := key.m["Flockdeck"]; got != `"C:\Program Files\Flockdeck\flockdeck-app.exe" --background` {
		t.Fatalf("the Run key holds %q", got)
	}
}
