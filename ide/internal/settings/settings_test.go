package settings

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func open(t *testing.T, dir string) (*Store, *files.Projects) {
	t.Helper()
	p, err := files.OpenProjects(dir)
	if err != nil {
		t.Fatal(err)
	}
	return New(p), p
}

func TestSettingsSurviveARestartAndKeepTheProjects(t *testing.T) {
	dir := t.TempDir()
	s, p := open(t, dir)
	if _, err := p.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(); !got.Editor.FoldGutter {
		t.Error("the fold gutter is off before it was turned off")
	}
	accent := "#56c2a8"
	keys := map[string]string{"waitingNext": "Alt+KeyN", "replace": "Mod+Shift+KeyE"}
	if _, err := s.Set(proto.SettingsPatch{Accent: &accent, Shortcuts: &keys, Editor: &proto.EditorSettings{}}); err != nil {
		t.Fatal(err)
	}
	again, p2 := open(t, dir)
	got, err := again.Get()
	if err != nil {
		t.Fatal(err)
	}
	if got.Accent != accent || got.Shortcuts["waitingNext"] != "Alt+KeyN" || got.Shortcuts["replace"] != "Mod+Shift+KeyE" || got.Terminal.Scrollback != 10000 || got.Editor.FoldGutter {
		t.Errorf("after a restart: %+v", got)
	}
	if len(p2.List()) != 1 {
		t.Error("the projects were lost")
	}
}

func TestBadPatchesChangeNothing(t *testing.T) {
	s, _ := open(t, t.TempDir())
	bad := "red"
	small := Defaults().Terminal
	small.Scrollback = 5
	forever := proto.HistorySettings{KeepDays: 1000, MaxMB: 256}
	tiny := proto.HistorySettings{KeepDays: 30, MaxMB: 1}
	for _, p := range []proto.SettingsPatch{
		{Accent: &bad},
		{Terminal: &small},
		{History: &forever},
		{History: &tiny},
		{Shortcuts: &map[string]string{"nothing": "Alt+KeyN"}},
		{Shortcuts: &map[string]string{"dock": "KeyN"}},
		{Shortcuts: &map[string]string{"dock": "Mod+Minus"}},
		{Shortcuts: &map[string]string{"dock": "Mod+Shift+Equal"}},
		{Shortcuts: &map[string]string{"dock": "Mod+Shift+BracketLeft"}},
		{Shortcuts: &map[string]string{"dock": "Alt+KeyN", "files": "Alt+KeyN"}},
		{Todo: &[]string{}},
		{Todo: &[]string{"TO DO"}},
		{Todo: &[]string{"TODO|.*"}},
		{Todo: &[]string{"TODO", "TODO"}},
	} {
		if _, err := s.Set(p); err == nil {
			t.Errorf("accepted %+v", p)
		}
	}
	got, _ := s.Get()
	if got.Accent != Defaults().Accent || len(got.Shortcuts) != 0 || got.Terminal != Defaults().Terminal || got.History != Defaults().History {
		t.Errorf("changed: %+v", got)
	}
	if !slices.Equal(got.Todo, []string{"TODO", "FIXME", "HACK", "XXX"}) {
		t.Errorf("TODO words %v", got.Todo)
	}
	if got, err := s.Set(proto.SettingsPatch{Todo: &[]string{"TODO", "NOTE"}}); err != nil || !slices.Equal(got.Todo, []string{"TODO", "NOTE"}) {
		t.Errorf("TODO words not set: %v %v", got.Todo, err)
	}
	// Back and Forward default to Alt+- and Alt+=, and to Cmd+[ and Cmd+] on a
	// Mac; those keys can be given.
	if got, err := s.Set(proto.SettingsPatch{Shortcuts: &map[string]string{"back": "Mod+BracketLeft", "forward": "Alt+Shift+Equal"}}); err != nil || got.Shortcuts["back"] != "Mod+BracketLeft" {
		t.Errorf("minus and equal refused: %+v %v", got.Shortcuts, err)
	}
	// Settings defaults to Ctrl+, and Cmd+,; a comma goes with Mod alone.
	if got, err := s.Set(proto.SettingsPatch{Shortcuts: &map[string]string{"settings": "Mod+Comma"}, MacShortcuts: &map[string]string{"settings": "Mod+Comma"}}); err != nil || got.MacShortcuts["settings"] != "Mod+Comma" {
		t.Errorf("a comma refused: %+v %v", got.MacShortcuts, err)
	}
	for _, c := range []string{"Alt+Comma", "Mod+Shift+Comma", "Comma"} {
		if _, err := s.Set(proto.SettingsPatch{MacShortcuts: &map[string]string{"settings": c}}); err == nil {
			t.Errorf("%s was taken", c)
		}
	}
	if _, err := s.Set(proto.SettingsPatch{Shortcuts: &map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	week := proto.HistorySettings{KeepDays: 7, MaxMB: 64}
	if got, err := s.Set(proto.SettingsPatch{History: &week}); err != nil || got.History != week {
		t.Errorf("local history limits not set: %+v %v", got.History, err)
	}
}

func TestAHandEditedValueGivesWayToTheDefault(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"settings":{"accent":"x","terminal":{"scrollback":2000},"history":{"keepDays":0,"maxMB":64}}}`), 0o600)
	s, _ := open(t, dir)
	got, err := s.Get()
	if err != nil {
		t.Fatal(err)
	}
	if got.Accent != Defaults().Accent || got.Terminal.Scrollback != 2000 || got.Terminal.FontSize != 12.5 || got.History != (proto.HistorySettings{KeepDays: Defaults().History.KeepDays, MaxMB: 64}) {
		t.Errorf("got %+v", got)
	}
}

// A bad value edited into the file gives way alone: a misspelt cursor took
// the font size and scrollback with it. Every value of each group is kept
// when it is good, so one this file forgets to check alone is noticed.
func TestABadValueGivesWayAloneAndTheRestOfItsGroupStays(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"settings":{"terminal":{"fontSize":15,"scrollback":5000,"cursor":"beam","cursorBlink":false},"history":{"keepDays":90,"maxMB":1}}}`), 0o600)
	s, _ := open(t, dir)
	got, err := s.Get()
	if err != nil {
		t.Fatal(err)
	}
	if want := (proto.TerminalSettings{FontSize: 15, Scrollback: 5000, Cursor: Defaults().Terminal.Cursor, CursorBlink: false}); got.Terminal != want {
		t.Errorf("terminal: %+v, want %+v", got.Terminal, want)
	}
	if want := (proto.HistorySettings{KeepDays: 90, MaxMB: Defaults().History.MaxMB}); got.History != want {
		t.Errorf("history: %+v, want %+v", got.History, want)
	}

	good := `{"settings":{"terminal":{"fontSize":17,"scrollback":3000,"cursor":"bar","cursorBlink":false},"history":{"keepDays":7,"maxMB":512}}}`
	dir = t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(good), 0o600)
	s, _ = open(t, dir)
	got, _ = s.Get()
	if want := (proto.TerminalSettings{FontSize: 17, Scrollback: 3000, Cursor: "bar"}); got.Terminal != want {
		t.Errorf("a good terminal: %+v, want %+v", got.Terminal, want)
	}
	if want := (proto.HistorySettings{KeepDays: 7, MaxMB: 512}); got.History != want {
		t.Errorf("a good history: %+v, want %+v", got.History, want)
	}
	// Every value of each group is set above.
	if n := reflect.TypeFor[proto.TerminalSettings]().NumField(); n != 4 {
		t.Errorf("the terminal has %d settings: give each a value here and a check in valid", n)
	}
	if n := reflect.TypeFor[proto.HistorySettings]().NumField(); n != 2 {
		t.Errorf("history has %d settings: give each a value here and a check in valid", n)
	}
}

// A value of the wrong JSON type, such as a number where a colour goes, used to
// fail every settings.get and settings.set, so the page could not repair it.
func TestAWrongTypeGivesWayToTheDefault(t *testing.T) {
	for _, raw := range []string{
		`{"settings":{"accent":5,"terminal":{"scrollback":2000}}}`,
		`{"settings":{"terminal":{"fontSize":"big","scrollback":2000}}}`,
		`{"settings":{"shortcuts":["dock"],"terminal":{"scrollback":2000}}}`,
		`{"settings":"oops"}`,
	} {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "config.json"), []byte(raw), 0o600)
		s, _ := open(t, dir)
		got, err := s.Get()
		if err != nil {
			t.Errorf("%s: %v", raw, err)
			continue
		}
		if got.Accent != Defaults().Accent || got.Terminal.FontSize != 12.5 || got.Shortcuts == nil {
			t.Errorf("%s: got %+v", raw, got)
		}
		accent := "#b18cff"
		if got, err := s.Set(proto.SettingsPatch{Accent: &accent}); err != nil || got.Accent != accent {
			t.Errorf("%s: set gave %+v, %v", raw, got, err)
		}
	}
}

// Settings written by a newer version, opened by this one: a shortcut for an
// action it does not know, or a setting it does not have, used to reset every
// changed shortcut, and the next change dropped what it did not know.
func TestANewerVersionsSettingsAreKept(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"settings":{"shortcuts":{"files":"Alt+Shift+KeyF","later":"Alt+KeyN"},"later":{"on":true}}}`), 0o600)
	s, _ := open(t, dir)
	got, err := s.Get()
	if err != nil {
		t.Fatal(err)
	}
	if got.Shortcuts["files"] != "Alt+Shift+KeyF" {
		t.Fatalf("the changed shortcut went: %+v", got.Shortcuts)
	}
	accent := "#b18cff"
	if _, err := s.Set(proto.SettingsPatch{Accent: &accent}); err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{"files": "Alt+Shift+KeyG"}
	if _, err := s.Set(proto.SettingsPatch{Shortcuts: &keys}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	for _, want := range []string{`"later":{"on":true}`, `"later":"Alt+KeyN"`, `"files":"Alt+Shift+KeyG"`} {
		if !strings.Contains(strings.Join(strings.Fields(string(raw)), ""), want) {
			t.Errorf("config.json lost %s: %s", want, raw)
		}
	}
}

// Every shortcut the window lists can be changed: the host knows each action.
func TestTheHostKnowsEveryShortcutTheWindowLists(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "settings", "keys.ts"))
	if err != nil {
		t.Fatal(err)
	}
	list, _, _ := strings.Cut(string(src)[strings.Index(string(src), "export const shortcutList"):], "];")
	ids := regexp.MustCompile(`\{ id: "(\w+)"`).FindAllStringSubmatch(list, -1)
	var web []string
	for _, m := range ids {
		web = append(web, m[1])
	}
	if !slices.Equal(web, actions) {
		t.Errorf("the window lists %v, the host knows %v", web, actions)
	}
}

// Each platform keeps its own changes. Cmd+Option is a Mac combo; elsewhere
// Ctrl+Alt is AltGr, so it is refused there.
func TestShortcutsAreChangedPerPlatform(t *testing.T) {
	s, _ := open(t, t.TempDir())
	if _, err := s.Set(proto.SettingsPatch{Shortcuts: &map[string]string{"files": "Mod+Alt+Digit1"}}); err == nil {
		t.Error("Ctrl+Alt was accepted for Windows and Linux")
	}
	got, err := s.Set(proto.SettingsPatch{MacShortcuts: &map[string]string{"files": "Mod+Alt+Digit9"}})
	if err != nil || got.MacShortcuts["files"] != "Mod+Alt+Digit9" || len(got.Shortcuts) != 0 {
		t.Fatalf("mac change: %+v %+v %v", got.MacShortcuts, got.Shortcuts, err)
	}
	got, err = s.Set(proto.SettingsPatch{Shortcuts: &map[string]string{"files": "Alt+Digit9"}})
	if err != nil || got.Shortcuts["files"] != "Alt+Digit9" || got.MacShortcuts["files"] != "Mod+Alt+Digit9" {
		t.Fatalf("other change: %+v %+v %v", got.Shortcuts, got.MacShortcuts, err)
	}
}

// Split right's Ctrl+\ (Cmd+\) can be given to another action on either
// platform; a backslash with Alt or Shift cannot.
func TestABackslashGoesWithModAlone(t *testing.T) {
	s, _ := open(t, t.TempDir())
	got, err := s.Set(proto.SettingsPatch{Shortcuts: &map[string]string{"commandBox": "Mod+Backslash"}, MacShortcuts: &map[string]string{"commandBox": "Mod+Backslash"}})
	if err != nil || got.Shortcuts["commandBox"] != "Mod+Backslash" || got.MacShortcuts["commandBox"] != "Mod+Backslash" {
		t.Fatalf("set %+v %+v, %v", got.Shortcuts, got.MacShortcuts, err)
	}
	for _, bad := range []string{"Alt+Backslash", "Mod+Shift+Backslash"} {
		if _, err := s.Set(proto.SettingsPatch{Shortcuts: &map[string]string{"splitRight": bad}}); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
}

// The js-debug path is kept trimmed when it is a whole path, and refused
// when it is relative or holds control characters.
func TestTheJSDebugPathIsAWholePath(t *testing.T) {
	s, _ := open(t, t.TempDir())
	whole := filepath.Join(t.TempDir(), "js-debug", "src", "dapDebugServer.js")
	for _, bad := range []string{"dapDebugServer.js", "js-debug/src/dapDebugServer.js", filepath.Join(filepath.Dir(whole), "a\x1b[2Jb.js"), strings.Repeat("x", proto.MaxSettingsPath+1)} {
		if _, err := s.Set(proto.SettingsPatch{Debug: &proto.DebugSettings{JSDebug: bad}}); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	got, err := s.Set(proto.SettingsPatch{Debug: &proto.DebugSettings{JSDebug: "  " + whole + " "}})
	if err != nil || got.Debug.JSDebug != whole {
		t.Fatalf("set %+v, %v", got.Debug, err)
	}
	if got, err := s.Set(proto.SettingsPatch{Debug: &proto.DebugSettings{}}); err != nil || got.Debug.JSDebug != "" {
		t.Errorf("not cleared: %+v, %v", got.Debug, err)
	}
}

// A setting this version took out leaves the file at the next start, with
// what else the file holds kept as it was; a file without one is not written.
func TestARemovedSettingIsDroppedFromTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	os.WriteFile(path, []byte(`{"settings":{"accent":"#b18cff","terminal":{"fontSize":14,"scrollback":5000,"cursor":"bar","cursorBlink":false,"screenReader":true},"later":{"on":true}}}`), 0o600)
	s, _ := open(t, dir)
	if err := s.Tidy(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	flat := strings.Join(strings.Fields(string(raw)), "")
	if strings.Contains(flat, "screenReader") {
		t.Errorf("the removed setting is still there: %s", raw)
	}
	for _, want := range []string{`"fontSize":14`, `"cursor":"bar"`, `"later":{"on":true}`, `"accent":"#b18cff"`} {
		if !strings.Contains(flat, want) {
			t.Errorf("config.json lost %s: %s", want, raw)
		}
	}
	if got, _ := s.Get(); got.Terminal.FontSize != 14 || got.Accent != "#b18cff" {
		t.Errorf("settings after the tidy: %+v", got)
	}

	// Nothing to drop: the file is left alone.
	before, _ := os.Stat(path)
	os.Chtimes(path, before.ModTime().Add(-time.Hour), before.ModTime().Add(-time.Hour))
	before, _ = os.Stat(path)
	if err := s.Tidy(); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.Stat(path); !after.ModTime().Equal(before.ModTime()) {
		t.Error("a file with nothing removed was written")
	}
}

// Asking before a session starts on a computer short of memory is on until
// it is turned off, which a restart keeps.
func TestAskingWhenMemoryIsLowIsOnUntilTurnedOff(t *testing.T) {
	dir := t.TempDir()
	s, _ := open(t, dir)
	if got, _ := s.Get(); !got.MemoryAsk {
		t.Fatal("off before it was turned off")
	}
	off := false
	if _, err := s.Set(proto.SettingsPatch{MemoryAsk: &off}); err != nil {
		t.Fatal(err)
	}
	again, _ := open(t, dir)
	if got, _ := again.Get(); got.MemoryAsk {
		t.Error("on again after a restart")
	}
}

// config.json as v1.0.14 wrote it, with settings changed from their
// defaults, loads here: what it holds is kept, and memoryAsk, which came
// after it, is on. A change made here keeps the rest.
func TestTheSettingsV1014WroteLoad(t *testing.T) {
	dir := t.TempDir()
	b, err := os.ReadFile(filepath.Join("testdata", "v1.0.14-config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	kept := func(got proto.Settings) bool {
		return got.Accent == "#56c2a8" && got.Shortcuts["waitingNext"] == "Alt+KeyN" && !got.UpdateCheck &&
			slices.Equal(got.Todo, []string{"TODO", "FIXME", "HACK"}) &&
			got.Terminal == proto.TerminalSettings{FontSize: 14, Scrollback: 5000, Cursor: "bar", CursorBlink: false}
	}
	s, _ := open(t, dir)
	got, err := s.Get()
	if err != nil {
		t.Fatal(err)
	}
	if !kept(got) || !got.MemoryAsk {
		t.Fatalf("read %+v", got)
	}
	off := false
	if _, err := s.Set(proto.SettingsPatch{MemoryAsk: &off}); err != nil {
		t.Fatal(err)
	}
	again, _ := open(t, dir)
	if got, _ := again.Get(); !kept(got) || got.MemoryAsk {
		t.Errorf("after a change and a restart: %+v", got)
	}
}

// A change goes to the Owner windows as settings.changed; a Watch device,
// which cannot read the settings, hears nothing of them.
func TestAChangeIsNotSentToAWatchDevice(t *testing.T) {
	p, err := files.OpenProjects(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := api.New(api.Options{})
	Register(srv, p)
	heard := func(c *apitest.Client) *int {
		n := new(int)
		c.OnFrame = func(f proto.Frame) {
			var e proto.Notification
			if json.Unmarshal(f.Payload, &e) == nil && e.Event == "settings.changed" {
				*n++
			}
		}
		return n
	}
	owner := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	watch := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	ownerHeard, watchHeard := heard(owner), heard(watch)
	accent := "#56c2a8"
	if e := owner.Call("settings.set", proto.SettingsPatch{Accent: &accent}, nil); e != nil {
		t.Fatal(e)
	}
	// A call answered after the event means it has been read.
	_ = owner.Call("hello", proto.HelloParams{Major: proto.Major}, nil)
	_ = watch.Call("hello", proto.HelloParams{Major: proto.Major}, nil)
	if *ownerHeard != 1 || *watchHeard != 0 {
		t.Errorf("the Owner heard %d changes and the Watch device %d", *ownerHeard, *watchHeard)
	}
}
