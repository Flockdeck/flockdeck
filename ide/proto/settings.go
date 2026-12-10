package proto

// Settings are the host's own, kept under "settings" in config.json and shared
// by every window and paired device.
type Settings struct {
	Accent string `json:"accent"`
	// Shortcuts holds only the changed ones: action name to combo, such as
	// "Alt+KeyJ" or "Mod+KeyP", where Mod is Ctrl, or Cmd on a Mac.
	Shortcuts map[string]string `json:"shortcuts"`
	Terminal  TerminalSettings  `json:"terminal"`
	// UpdateCheck looks for a release once a day. Nothing installs by itself.
	UpdateCheck bool            `json:"updateCheck"`
	History     HistorySettings `json:"history"`
}

// HistorySettings bound the local history: versions older than KeepDays go,
// then the oldest until what is kept fits in MaxMB.
type HistorySettings struct {
	KeepDays int `json:"keepDays"`
	MaxMB    int `json:"maxMB"`
}

// TerminalSettings are how terminals are drawn.
type TerminalSettings struct {
	FontSize     float64 `json:"fontSize"`
	Scrollback   int     `json:"scrollback"`
	Cursor       string  `json:"cursor"` // block, bar or underline
	CursorBlink  bool    `json:"cursorBlink"`
	ScreenReader bool    `json:"screenReader"`
}

// SettingsPatch changes the fields it carries and leaves the rest.
type SettingsPatch struct {
	Accent *string `json:"accent,omitempty"`
	// Shortcuts replaces every changed shortcut; an empty map restores all.
	Shortcuts   *map[string]string `json:"shortcuts,omitempty"`
	Terminal    *TerminalSettings  `json:"terminal,omitempty"`
	UpdateCheck *bool              `json:"updateCheck,omitempty"`
	History     *HistorySettings   `json:"history,omitempty"`
}
