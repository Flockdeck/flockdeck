package proto

// Settings are the host's own, kept under "settings" in config.json and shared
// by every window and paired device.
type Settings struct {
	Accent string `json:"accent"`
	// Shortcuts holds only the changed ones on Windows and Linux: action name
	// to combo, such as "Alt+KeyJ" or "Mod+KeyP", where Mod is Ctrl.
	Shortcuts map[string]string `json:"shortcuts"`
	// MacShortcuts holds those changed on a Mac, where Mod is Cmd and
	// "Mod+Alt+" (Cmd+Option) is allowed too.
	MacShortcuts map[string]string `json:"macShortcuts"`
	Terminal     TerminalSettings  `json:"terminal"`
	Editor       EditorSettings    `json:"editor"`
	// UpdateCheck looks for a release once a day. Nothing installs by itself.
	UpdateCheck bool            `json:"updateCheck"`
	History     HistorySettings `json:"history"`
	// Todo is the words a comment starts a TODO item with, as files.todos
	// finds them: whole words, in this letter case.
	Todo  []string      `json:"todo"`
	Debug DebugSettings `json:"debug"`
	// MemoryAsk asks before a session starts when the computer would be left
	// short of memory.
	MemoryAsk bool `json:"memoryAsk"`
}

// OwnersOnly keeps settings.changed to Owner connections, as settings.get
// is.
func (Settings) OwnersOnly() bool { return true }

// DebugSettings are where the host finds a debug adapter it does not come
// with.
type DebugSettings struct {
	// JSDebug is the path to js-debug: its dapDebugServer.js, run under
	// node, or a program that starts it. Empty looks for js-debug-adapter on
	// the PATH.
	JSDebug string `json:"jsDebug"`
}

// MaxSettingsPath bounds a path in the settings.
const MaxSettingsPath = 1024

// MaxTodoWords and MaxTodoWord bound Settings.Todo: how many words, and the
// bytes of each.
const (
	MaxTodoWords = 20
	MaxTodoWord  = 40
)

// HistorySettings bound the local history: versions older than KeepDays go,
// then the oldest until what is kept fits in MaxMB.
type HistorySettings struct {
	KeepDays int `json:"keepDays"`
	MaxMB    int `json:"maxMB"`
}

// TerminalSettings are how terminals are drawn.
type TerminalSettings struct {
	FontSize    float64 `json:"fontSize"`
	Scrollback  int     `json:"scrollback"`
	Cursor      string  `json:"cursor"` // block, bar or underline
	CursorBlink bool    `json:"cursorBlink"`
}

// EditorSettings are how code editors are drawn.
type EditorSettings struct {
	FoldGutter  bool `json:"foldGutter"`  // fold markers beside the line numbers
	InlayHints  bool `json:"inlayHints"`  // the language server's notes, such as types, between the code
	StickyLines bool `json:"stickyLines"` // the first lines of the blocks scrolled into stay at the top
}

// SettingsPatch changes the fields it carries and leaves the rest.
type SettingsPatch struct {
	Accent *string `json:"accent,omitempty"`
	// Shortcuts and MacShortcuts replace every changed shortcut of their
	// platform; an empty map restores all of them.
	Shortcuts    *map[string]string `json:"shortcuts,omitempty"`
	MacShortcuts *map[string]string `json:"macShortcuts,omitempty"`
	Terminal     *TerminalSettings  `json:"terminal,omitempty"`
	Editor       *EditorSettings    `json:"editor,omitempty"`
	UpdateCheck  *bool              `json:"updateCheck,omitempty"`
	History      *HistorySettings   `json:"history,omitempty"`
	Todo         *[]string          `json:"todo,omitempty"`
	Debug        *DebugSettings     `json:"debug,omitempty"`
	MemoryAsk    *bool              `json:"memoryAsk,omitempty"`
}
