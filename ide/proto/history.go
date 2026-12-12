package proto

// AuthorKind says who wrote a version of a file.
type AuthorKind string

const (
	AuthorUnknown AuthorKind = ""        // seen on disk, writer not known
	AuthorYou     AuthorKind = "you"     // saved or restored in Flockdeck
	AuthorSession AuthorKind = "session" // a Claude session's edit
	AuthorGit     AuthorKind = "git"     // a revert, pull, merge or conflict resolution
)

// HistoryAuthor is who wrote a version. Name is the session's name.
type HistoryAuthor struct {
	Kind AuthorKind `json:"kind"`
	Name string     `json:"name,omitempty"`
}

// HistoryEntry is one kept version of a file.
type HistoryEntry struct {
	ID   string        `json:"id"`
	Path string        `json:"path"`
	At   string        `json:"at"` // RFC 3339
	By   HistoryAuthor `json:"by"`
	Size int64         `json:"size"`
	// Restored marks the version a restore wrote.
	Restored bool `json:"restored,omitempty"`
}

// HistoryList is a file's versions, newest first.
type HistoryList struct {
	Entries []HistoryEntry `json:"entries"`
}

// HistoryFile is a file under a folder that has history: its newest version,
// how many there are, and whether it is still on disk.
type HistoryFile struct {
	Latest HistoryEntry `json:"latest"`
	Count  int          `json:"count"`
	Exists bool         `json:"exists"`
}

// HistoryFolder lists the files under a folder with history, by path.
type HistoryFolder struct {
	Files []HistoryFile `json:"files"`
}

// HistoryParams names one version of a file.
type HistoryParams struct {
	CheckoutParams
	Path string `json:"path"`
	ID   string `json:"id"`
	// While, for history.restore, is a version the file must still hold, or
	// the restore is refused with CodeConflict. Empty restores whatever the
	// file holds now.
	While string `json:"while,omitempty"`
}
