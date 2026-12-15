// Package store persists the window layout between runs.
//
// Only the shape of the workspace is saved: tabs, splits, working directories,
// pane ids, which agent and model each pane runs, and the size each pane's
// terminal was last drawn at.
// Conversation history lives in the agent's own transcript store and is
// reattached by id, which is why pane ids are generated as UUIDs.
package store

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Version is the schema version of the persisted state.
//
// Version 2 is where a pane began saying which agent it runs and which model
// it was asked for. A layout of any other version is not read: Load moves it
// aside as a .damaged file and the project opens empty.
const Version = 2

// Node mirrors layout.Node in a form that survives a round trip through JSON.
type Node struct {
	Pane     *Pane   `json:"pane,omitempty"`
	Dir      string  `json:"dir,omitempty"` // "h" or "v"
	Weight   float64 `json:"weight,omitempty"`
	Children []*Node `json:"children,omitempty"`
}

// Pane is a single restored pane.
type Pane struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // "agent" or "shell"
	Cwd  string `json:"cwd"`
	Name string `json:"name,omitempty"`
	// Agent is the id of the agent an agent pane runs, and Model the model it
	// was asked for. Both are absent for a shell pane, and an absent Agent on
	// an agent pane means whatever the catalog's default is. That is what a
	// layout written before panes could choose meant, and what a fresh pane
	// opened with one keystroke still means.
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
	// Routed names the rule that chose Model, and RoutedFrom the model the
	// pane would have run without it. Both are absent for a model chosen by
	// hand or by default, which is every pane of a layout written before
	// routing, and they come back with the pane so its header goes on saying
	// the model was routed. RoutedFromAgent names the agent RoutedFrom
	// belongs to, absent unless routing moved the pane to another agent, not
	// only another model.
	Routed          string `json:"routed,omitempty"`
	RoutedFrom      string `json:"routedFrom,omitempty"`
	RoutedFromAgent string `json:"routedFromAgent,omitempty"`
	// Task is what a spawned pane was asked to do. It is kept so a restored
	// agent can still be told why its pane exists.
	Task string `json:"task,omitempty"`
	// Label is what the pane is called for its work, absent when it has none.
	// See workspace.Pane.Label.
	Label string `json:"label,omitempty"`
	// LabelAuto says the label was made from the task. See workspace.Pane.LabelAuto.
	LabelAuto bool `json:"labelAuto,omitempty"`
	// BatonID is the id of the baton the pane was started from, absent for a
	// pane that began without one. See workspace.Pane.BatonID.
	BatonID string `json:"baton,omitempty"`
	// Role is the id of the role the pane was started as, absent for a pane
	// that began without one. See workspace.Pane.Role.
	Role string `json:"role,omitempty"`
	// Root is the project the pane belongs to, written only when it is not the
	// project of the tab holding it. A tab may show agents from more than one
	// project, and without this a borrowed pane would come back counted
	// against the tab's project: shown under the wrong name, stopped when the
	// wrong project was closed, and told it was working somewhere it was not.
	//
	// Absent means the tab's own project, which is what every layout written
	// before this meant.
	Root string `json:"root,omitempty"`
	// Conversation is the agent's own id for the conversation the pane is in,
	// written only when that is no longer the pane's id: Claude Code carries on
	// under a new one after /clear. Absent means the pane's id, which is what
	// every layout written before this meant.
	Conversation string `json:"conversation,omitempty"`
	// Cols and Rows are the size the pane's terminal was last drawn at, so a
	// restored pane starts at that size rather than at eighty by twenty-four.
	// Absent, which is every layout written before this, means the default.
	Cols int `json:"cols,omitempty"`
	Rows int `json:"rows,omitempty"`
	// Parent is the id of the pane whose agent started this one with its own
	// `flockdeck spawn`, absent for a pane the user started themselves. See
	// workspace.Pane.Parent.
	Parent string `json:"parent,omitempty"`
	// Locked is set for a pane the user locked so it cannot be closed. See
	// workspace.Pane.Locked.
	Locked bool `json:"locked,omitempty"`
	// Recording is set for a pane whose agent interaction is being written to
	// a transcript. See workspace.Pane.Recording.
	Recording bool `json:"recording,omitempty"`
	// Transport is "structured" for a pane whose agent is driven over the Agent
	// Client Protocol, and absent for a terminal pane. A restored structured pane
	// reopens its session (see ACPSession). See workspace.Transport.
	Transport string `json:"transport,omitempty"`
	// ACPSession is the agent's id of the session a structured pane was in, so a
	// restored pane reopens it (session/load or session/resume) when its agent
	// can, and starts a new session when it cannot. Absent for a terminal pane
	// and for a layout saved before it was kept.
	ACPSession string `json:"acpSession,omitempty"`
	// AutoReview is the pane's auto-review switch. A pointer so a layout saved
	// before it was kept (absent) is told apart from an explicit off: absent
	// takes Prefs.AutoReviewDefault on restore, false stays off. See
	// workspace.Pane.AutoReview.
	AutoReview *bool `json:"autoReview,omitempty"`
}

// DirGuard, when set, is called with the config directory Dir has resolved,
// before anything is created or read there. Test builds set it (see
// internal/testiso) to refuse the developer's real directory; it is nil in
// the program.
var DirGuard func(dir string)

// DirName is the name of the state directory under the user's config
// directory. A program with its own state sets it once, before anything calls
// Dir: the IDE does so in ide/internal/state.
var DirName = "flockdeck"

// Dir returns the per-user directory holding Flockdeck's state.
//
// It is kept private to the user. Below it sit the local server's auth token
// and the generated settings handed to each agent; the files themselves are
// written 0600, but a world-readable directory still lets any other account
// on the machine list them and read whatever was not written by this
// package.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate config dir: %w", err)
	}
	if DirGuard != nil {
		DirGuard(base)
	}
	dir := filepath.Join(base, DirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create config dir: %w", err)
	}
	makePrivate(dir)
	return dir, nil
}

// makePrivate narrows a directory that was created before it was kept private,
// or by a umask that let group and other in. Windows does not express
// permissions this way and os.Chmod there means something else entirely, so it
// is left alone.
func makePrivate(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	fi, err := os.Stat(dir)
	if err != nil || fi.Mode().Perm()&0o077 == 0 {
		return
	}
	_ = os.Chmod(dir, 0o700)
}

// WriteAtomic is writeAtomic for the packages that keep a file of their own in
// the state directory. It carries the same promise (the old file or the new
// one, never a mixture) and the same 0600, which is what any file sitting
// beside the local server's token wants too.
func WriteAtomic(path string, data []byte) error { return writeAtomic(path, data) }

// writeLocks holds one lock for each file writeAtomic writes. Saves made by
// this process queue for the file they replace instead of racing each other to
// the rename: on Windows a rename onto a file another save is reading, or is
// renaming onto, is refused, and eight at once on a slow machine could wait
// out renameWithRetry's whole budget. The retry is still there for a second
// instance, which a lock in this process cannot reach.
var writeLocks sync.Map // cleaned path -> *sync.Mutex

func writeLock(path string) *sync.Mutex {
	m, _ := writeLocks.LoadOrStore(filepath.Clean(path), new(sync.Mutex))
	return m.(*sync.Mutex)
}

// beforeRename, when set, is called by writeAtomic just before it renames the
// finished file into place, so that a test can see how many saves are there
// at once.
var beforeRename func(path string)

// writeFile writes the temporary file. A test makes it fail part way, as a full
// disk does.
var writeFile = (*os.File).Write

// writeAtomic replaces a file with new contents, leaving either the old file
// or the new one behind and never a half-written mixture of the two.
//
// The temporary file gets a unique name because two instances can be running at
// once: with a shared "<name>.tmp" one process could rename the other's
// half-written file into place. It is flushed to disk before the rename, since
// a rename that reaches the disk ahead of the contents it names would leave an
// empty file after a crash.
func writeAtomic(path string, data []byte) error {
	mu := writeLock(path)
	mu.Lock()
	defer mu.Unlock()

	// A file already holding these bytes does not need writing. The save on the
	// way out writes every open project's layout and the list of which ones
	// were open, and all but the one project the user was actually working in
	// are unchanged: for each of those this is a file creation, a flush to the
	// device and a rename that buy nothing. It also takes away a chance for a
	// second instance's save to be the one that loses, which is the reason
	// ForgetRecent already declines to rewrite a list it did not change.
	//
	// The length is looked at before the contents. Reading a file that has
	// changed since the last look is not free on Windows: it is the moment the
	// virus scanner reads it too, and here that costs several times what the
	// whole write does. Reading one that has not changed is served from the
	// cache. A layout that has changed has nearly always changed length, so
	// the stat sends those straight to the write and the read is paid almost
	// only where it is about to save one.
	if fi, err := os.Stat(path); err == nil && fi.Size() == int64(len(data)) {
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
			return nil
		}
	}
	dir, base := filepath.Split(path)
	f, err := os.CreateTemp(dir, base+".tmp*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // no-op once the rename below has succeeded

	if _, err := writeFile(f, data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	// os.CreateTemp already makes the file 0600, which is what these state
	// files want: they carry the local server's auth token.
	if beforeRename != nil {
		beforeRename(path)
	}
	if err := renameWithRetry(tmp, path); err != nil {
		return err
	}
	syncDir(dir)
	return nil
}

// syncDir flushes a directory's own entries to disk.
//
// Syncing the file only promises its contents are there; the rename that gives
// them their name is a change to the directory, and on a crash before that
// reaches disk the file reverts to the version before this write. Failures are
// ignored: the rename has already happened, so the write did succeed.
//
// Windows is left out rather than left to fail. FlushFileBuffers wants a
// handle opened for writing and a directory cannot be opened that way here, so
// the call is refused every time. It was still paid for on every write: an
// open, a refusal and a close, a fifth of a millisecond each. The file system
// journals the rename regardless, which is why there was nothing to ask for in
// the first place.
func syncDir(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	if dir == "" {
		dir = "."
	}
	f, err := os.Open(dir)
	if err != nil {
		return
	}
	defer f.Close()
	_ = f.Sync()
}

// A file another process is holding open is the one failure in this package
// worth waiting out rather than reporting, so both the reads and the rename
// keep trying for this long before they give up.
//
// The budget is a length of time and not a count of tries, because what
// decides it is how long somebody else keeps the file, not how many times we
// ask. Backing off to a cap rather than doubling without one spends the same
// second on many more attempts, which is what a sparse tail of long holds
// needs. A second is a long time to spend on the way out; losing the layout is
// worse, and a rename that is never going to work is a broken installation
// that fails on every save anyway.
const (
	contentionBudget   = time.Second
	contentionMaxDelay = 32 * time.Millisecond
)

// backOff waits before the next attempt and returns the next wait, doubling up
// to the cap.
func backOff(delay time.Duration) time.Duration {
	time.Sleep(delay)
	if delay *= 2; delay > contentionMaxDelay {
		return contentionMaxDelay
	}
	return delay
}

// renameWithRetry replaces dst with src, waiting out anything holding dst.
//
// On Windows replacing a file fails outright while anything else has it open
// (any handle at all, whatever sharing it asked for), and these files are
// opened constantly: by the other instance saving or restoring at the same
// moment, and by the virus scanner and search indexer that follow every write
// in the user's AppData directory. On other platforms the first attempt always
// decides it.
//
// Most holds are gone by the first retry. Measured with four writers on one
// state directory, the tail reached eight tries, which was every try there
// used to be: the saves just past it were not slow, they were lost, and a lost
// save is a workspace the user does not get back.
func renameWithRetry(src, dst string) error {
	return WhileHeld(func() error { return os.Rename(src, dst) })
}

// WhileHeld runs replace, a rename over a file, again for as long as the
// contention budget allows while something else holds the file: on Windows
// the other instance, the virus scanner or the search indexer. Any other
// failure comes back at once.
func WhileHeld(replace func() error) error {
	deadline := time.Now().Add(contentionBudget)
	delay := time.Millisecond
	for {
		err := replace()
		if err == nil {
			return nil
		}
		// Only a file somebody else has open is worth waiting out. Anything
		// else (a missing source, a directory where the file goes, a disk that
		// is read-only) will be just as true a second from now, and waiting it
		// out cost a second a save: at shutdown, where every open project is
		// saved in turn, enough of them to run out the deadline before the
		// last layout was written.
		if !renameHeld(err) || time.Now().After(deadline) {
			return err
		}
		delay = backOff(delay)
	}
}

// RenameWithRetry is renameWithRetry for files other packages keep in the
// state directory. The key store is replaced the same way these files are and
// opened just as often: by every pane that starts, by the picker asking
// whether an agent has a key, and by the virus scanner after each save. So on
// Windows a save of it failed "Access is denied" whenever one of those had it
// open.
func RenameWithRetry(src, dst string) error { return renameWithRetry(src, dst) }
