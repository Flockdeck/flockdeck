// Package settings holds the host's settings and answers settings.get and
// settings.set. They are kept under "settings" in config.json.
package settings

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

const key = "settings"

// Config is the file the settings are kept in.
type Config interface {
	Saved
	SetValue(key string, v any) error
}

// Store reads and changes the settings.
type Store struct {
	mu     sync.Mutex
	config Config
}

// New returns the settings kept in config.
func New(config Config) *Store { return &Store{config: config} }

// Defaults is what nothing has been changed from.
func Defaults() proto.Settings {
	return proto.Settings{
		Accent:       "#5b83ff",
		UpdateCheck:  true,
		MemoryAsk:    true,
		Shortcuts:    map[string]string{},
		MacShortcuts: map[string]string{},
		Terminal:     proto.TerminalSettings{FontSize: 12.5, Scrollback: 10000, Cursor: "block", CursorBlink: true},
		History:      proto.HistorySettings{KeepDays: 30, MaxMB: 256},
		Editor:       proto.EditorSettings{FoldGutter: true, StickyLines: true},
		Todo:         []string{"TODO", "FIXME", "HACK", "XXX"},
	}
}

var accents = []string{"#5b83ff", "#b18cff", "#56c2a8"}

var actions = []string{"commandBox", "goToSymbol", "files", "sessions", "changes", "worktrees", "team", "structure", "problems", "dock", "waitingNext", "waitingPrev", "sessionNext", "sessionPrev", "save", "findInFiles", "replace", "rerun", "runToCursor", "evaluate", "back", "forward", "recentFiles", "recentLocations", "toggleBookmark", "mnemonicBookmark", "bookmarks", "settings", "selectInFiles", "splitRight"}

// combo is a shortcut: Mod or Alt with a letter, digit or function key; Alt
// with -, =, [ or ]; or Mod with [, ], a comma or a backslash. Mod with - or = is the editor's fold
// and the browser's zoom, and Mod+Shift with [ or ] is the browser's tab switch.
// macCombo also takes Mod and Alt together, which is Cmd+Option on a Mac;
// elsewhere it would be Ctrl+Alt, which is AltGr on Windows.
var (
	combo    = regexp.MustCompile(`^((Mod\+|Alt\+)(Shift\+)?(Key[A-Z]|Digit[0-9]|F([1-9]|1[0-2]))|Alt\+(Shift\+)?(Minus|Equal|BracketLeft|BracketRight)|Mod\+(BracketLeft|BracketRight|Comma|Backslash))$`)
	macCombo = regexp.MustCompile(`^((Mod\+|Alt\+|Mod\+Alt\+)(Shift\+)?(Key[A-Z]|Digit[0-9]|F([1-9]|1[0-2]))|Alt\+(Shift\+)?(Minus|Equal|BracketLeft|BracketRight)|(Mod\+|Mod\+Alt\+)Bracket(Left|Right)|Mod\+Comma|Mod\+Backslash)$`)
)

// A value that is not usable, say from a file edited by hand, gives way to the
// default rather than to an error.
func valid(s proto.Settings) proto.Settings {
	d := Defaults()
	if !slices.Contains(accents, s.Accent) {
		s.Accent = d.Accent
	}
	s.Shortcuts = usable(s.Shortcuts, false)
	s.MacShortcuts = usable(s.MacShortcuts, true)
	// Value by value: a cursor misspelt in the file took the font size and
	// scrollback with it, and a bad size the days history keeps.
	s.Terminal = eachValid(s.Terminal, d.Terminal, checkTerminal,
		func(f, t *proto.TerminalSettings) { t.FontSize = f.FontSize },
		func(f, t *proto.TerminalSettings) { t.Scrollback = f.Scrollback },
		func(f, t *proto.TerminalSettings) { t.Cursor = f.Cursor },
		func(f, t *proto.TerminalSettings) { t.CursorBlink = f.CursorBlink },
	)
	s.History = eachValid(s.History, d.History, checkHistory,
		func(f, t *proto.HistorySettings) { t.KeepDays = f.KeepDays },
		func(f, t *proto.HistorySettings) { t.MaxMB = f.MaxMB },
	)
	if checkTodo(s.Todo) != nil {
		s.Todo = d.Todo
	}
	if checkDebug(s.Debug) != nil {
		s.Debug = d.Debug
	}
	return s
}

// eachValid is v with each value that check refuses, put alone among d's,
// given way to d's. take copies one value from the first to the second.
func eachValid[T any](v, d T, check func(T) error, take ...func(from, to *T)) T {
	out := d
	for _, one := range take {
		try := out
		one(&v, &try)
		if check(try) == nil {
			out = try
		}
	}
	return out
}

// usable is the shortcuts of m this version can use: each for an action it
// knows, in a shape it takes, and the first, by action name, of two with the
// same keys. The rest, such as an action a newer version added, are left out
// one by one rather than taking every changed shortcut with them.
func usable(m map[string]string, mac bool) map[string]string {
	out := map[string]string{}
	used := map[string]bool{}
	for _, action := range slices.Sorted(maps.Keys(m)) {
		c := m[action]
		if checkShortcuts(map[string]string{action: c}, mac) != nil || used[c] {
			continue
		}
		used[c] = true
		out[action] = c
	}
	return out
}

func checkShortcuts(m map[string]string, mac bool) error {
	shape := combo
	if mac {
		shape = macCombo
	}
	used := map[string]bool{}
	for action, c := range m {
		if !slices.Contains(actions, action) {
			return api.Errorf(proto.CodeInvalid, "unknown shortcut action")
		}
		if !shape.MatchString(c) {
			return api.Errorf(proto.CodeInvalid, "a shortcut is Mod or Alt with a letter, digit or function key, Alt with -, =, [ or ], or Mod with [, ] or a comma")
		}
		if used[c] {
			return api.Errorf(proto.CodeInvalid, "two actions have the same shortcut")
		}
		used[c] = true
	}
	return nil
}

func checkTerminal(t proto.TerminalSettings) error {
	if t.FontSize < 11 || t.FontSize > 18 {
		return api.Errorf(proto.CodeInvalid, "the terminal font size is 11 to 18")
	}
	if t.Scrollback < 1000 || t.Scrollback > 100000 {
		return api.Errorf(proto.CodeInvalid, "scrollback is 1000 to 100000 lines")
	}
	if !slices.Contains([]string{"block", "bar", "underline"}, t.Cursor) {
		return api.Errorf(proto.CodeInvalid, "the cursor is block, bar or underline")
	}
	return nil
}

func checkHistory(h proto.HistorySettings) error {
	if h.KeepDays < 1 || h.KeepDays > 365 {
		return api.Errorf(proto.CodeInvalid, "local history keeps 1 to 365 days")
	}
	if h.MaxMB < 16 || h.MaxMB > 4096 {
		return api.Errorf(proto.CodeInvalid, "local history holds 16 to 4096 MB")
	}
	return nil
}

// Get returns every setting.
var todoWord = regexp.MustCompile(`^\w+$`)

// checkTodo refuses TODO words that would not be one word each, so that they
// go into a pattern as they are.
func checkTodo(words []string) error {
	if len(words) == 0 || len(words) > proto.MaxTodoWords {
		return api.Errorf(proto.CodeInvalid, "TODO needs 1 to %d words", proto.MaxTodoWords)
	}
	for i, w := range words {
		if len(w) > proto.MaxTodoWord || !todoWord.MatchString(w) {
			return api.Errorf(proto.CodeInvalid, "a TODO word is up to %d letters, digits or _", proto.MaxTodoWord)
		}
		if slices.Contains(words[:i], w) {
			return api.Errorf(proto.CodeInvalid, "%s is listed twice", w)
		}
	}
	return nil
}

// checkDebug refuses a js-debug path that is not a whole path of this
// computer: it is started in a terminal, so a relative one would depend on
// the folder that terminal opens in.
func checkDebug(d proto.DebugSettings) error {
	p := d.JSDebug
	switch {
	case p == "":
		return nil
	case len(p) > proto.MaxSettingsPath:
		return api.Errorf(proto.CodeTooLarge, "a path is at most %d bytes", proto.MaxSettingsPath)
	case strings.IndexFunc(p, unicode.IsControl) >= 0 || !filepath.IsAbs(p):
		return api.Errorf(proto.CodeInvalid, "give the whole path to js-debug's dapDebugServer.js, or to the program that starts it")
	}
	return nil
}

func (s *Store) Get() (proto.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.get()
}

func (s *Store) get() (proto.Settings, error) { return Read(s.config) }

// Saved is a config the settings can be read from.
type Saved interface {
	Value(key string, v any) error
}

// Read reads the settings kept in config, without a Store.
func Read(config Saved) (proto.Settings, error) {
	// Fields the file does not have keep their defaults.
	v := Defaults()
	// A value of the wrong type is skipped and the rest is read, so a file
	// edited by hand cannot leave the settings unreadable and unsettable.
	var wrongType *json.UnmarshalTypeError
	if err := config.Value(key, &v); err != nil && !errors.As(err, &wrongType) {
		return Defaults(), err
	}
	return valid(v), nil
}

// Set applies a patch, all of it or nothing.
func (s *Store) Set(p proto.SettingsPatch) (proto.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, err := s.get()
	if err != nil {
		return v, err
	}
	if p.Accent != nil {
		if !slices.Contains(accents, *p.Accent) {
			return v, api.Errorf(proto.CodeInvalid, "that accent colour is not available")
		}
		v.Accent = *p.Accent
	}
	if p.Shortcuts != nil {
		if err := checkShortcuts(*p.Shortcuts, false); err != nil {
			return v, err
		}
		v.Shortcuts = *p.Shortcuts
		if v.Shortcuts == nil {
			v.Shortcuts = map[string]string{}
		}
	}
	if p.MacShortcuts != nil {
		if err := checkShortcuts(*p.MacShortcuts, true); err != nil {
			return v, err
		}
		v.MacShortcuts = *p.MacShortcuts
		if v.MacShortcuts == nil {
			v.MacShortcuts = map[string]string{}
		}
	}
	if p.Terminal != nil {
		if err := checkTerminal(*p.Terminal); err != nil {
			return v, err
		}
		v.Terminal = *p.Terminal
	}
	if p.Editor != nil {
		v.Editor = *p.Editor
	}
	if p.UpdateCheck != nil {
		v.UpdateCheck = *p.UpdateCheck
	}
	if p.MemoryAsk != nil {
		v.MemoryAsk = *p.MemoryAsk
	}
	if p.History != nil {
		if err := checkHistory(*p.History); err != nil {
			return v, err
		}
		v.History = *p.History
	}
	if p.Todo != nil {
		if err := checkTodo(*p.Todo); err != nil {
			return v, err
		}
		v.Todo = *p.Todo
	}
	if p.Debug != nil {
		d := proto.DebugSettings{JSDebug: strings.TrimSpace(p.Debug.JSDebug)}
		if err := checkDebug(d); err != nil {
			return v, err
		}
		v.Debug = d
	}
	return v, s.config.SetValue(key, s.withUnknown(v))
}

// removed is each setting this version took out, by its path in the stored
// settings. It is dropped from the file, unlike a setting this version does
// not know, which a newer version may have written.
var removed = [][]string{
	// v1.0.14: screen reader mode is each device's own, kept by the window.
	{"terminal", "screenReader"},
}

// Tidy drops the removed settings from config, and writes nothing when it
// holds none. The host runs it once as it starts.
func (s *Store) Tidy() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var stored map[string]any
	if err := s.config.Value(key, &stored); err != nil || stored == nil {
		return nil
	}
	if !dropRemoved(stored) {
		return nil
	}
	return s.config.SetValue(key, stored)
}

// dropRemoved takes the removed settings out of stored, and reports whether
// it held any.
func dropRemoved(stored map[string]any) bool {
	dropped := false
	for _, path := range removed {
		at := stored
		for _, k := range path[:len(path)-1] {
			next, ok := at[k].(map[string]any)
			if !ok {
				at = nil
				break
			}
			at = next
		}
		last := path[len(path)-1]
		if _, ok := at[last]; ok && at != nil {
			delete(at, last)
			dropped = true
		}
	}
	return dropped
}

// withUnknown is v with what the file holds that this version does not know,
// so that a newer version's settings outlive a change made here: settings it
// has no field for, and shortcuts for actions it does not have, unless their
// keys are now another's.
func (s *Store) withUnknown(v proto.Settings) map[string]any {
	var stored map[string]json.RawMessage
	if s.config.Value(key, &stored) != nil {
		stored = nil
	}
	out := map[string]any{}
	if raw, err := json.Marshal(v); err == nil {
		var known map[string]json.RawMessage
		if json.Unmarshal(raw, &known) == nil {
			for k, val := range known {
				out[k] = val
			}
		}
	}
	for k, val := range stored {
		if _, ok := out[k]; !ok && !isRemoved(k) {
			out[k] = val
		}
	}
	out["shortcuts"] = withUnknownActions(v.Shortcuts, stored["shortcuts"])
	out["macShortcuts"] = withUnknownActions(v.MacShortcuts, stored["macShortcuts"])
	return out
}

// isRemoved reports whether k is a top-level setting this version took out.
func isRemoved(k string) bool {
	return slices.ContainsFunc(removed, func(path []string) bool { return len(path) == 1 && path[0] == k })
}

// withUnknownActions is mine with the shortcuts of raw for actions this
// version does not know, unless mine uses their keys.
func withUnknownActions(mine map[string]string, raw json.RawMessage) map[string]string {
	var stored map[string]string
	if json.Unmarshal(raw, &stored) != nil {
		return mine
	}
	out := maps.Clone(mine)
	if out == nil {
		out = map[string]string{}
	}
	taken := map[string]bool{}
	for _, c := range mine {
		taken[c] = true
	}
	for action, c := range stored {
		if !slices.Contains(actions, action) && !taken[c] {
			out[action] = c
		}
	}
	return out
}

// Register answers the settings methods.
func Register(srv *api.Server, config Config) *Store {
	s := New(config)
	// A failure leaves the old keys, which nothing reads, for the next start.
	_ = s.Tidy()
	srv.Handle("settings.get", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.Settings, error) {
		return s.Get()
	}))
	srv.Handle("settings.set", api.Func(func(_ context.Context, _ *api.Conn, p proto.SettingsPatch) (proto.Settings, error) {
		v, err := s.Set(p)
		if err == nil {
			srv.Broadcast("settings.changed", v)
		}
		return v, err
	}))
	return s
}
