package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/internal/store"
)

// dirEntry is one directory offered by the project picker.
type dirEntry struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	IsRepo bool   `json:"isRepo"`
	Hidden bool   `json:"hidden"`
}

type browseMsg struct {
	Type    string     `json:"type"`
	Path    string     `json:"path"`
	Parent  string     `json:"parent,omitempty"`
	IsRepo  bool       `json:"isRepo"`
	Entries []dirEntry `json:"entries"`
	Places  []dirEntry `json:"places"`
	Error   string     `json:"error,omitempty"`
	// Req is the req of the browse command this answers, so a window that asked
	// twice can tell a late answer from the latest one. Absent when the command had none.
	Req string `json:"req,omitempty"`
}

type recentsMsg struct {
	Type  string       `json:"type"`
	Items []recentView `json:"items"`
}

type recentView struct {
	Root   string `json:"root"`
	Name   string `json:"name"`
	Exists bool   `json:"exists"`
	Open   bool   `json:"open"`
	// Archived says this project is kept out of the picker's Recent
	// section; the picker's own Archived section is drawn from these
	// instead. See store.SetProjectArchived.
	Archived bool `json:"archived,omitempty"`
}

// browseDeskOnly is what a window reached through the relay is told when it
// lists a folder that is not inside an open or recent project.
const browseDeskOnly = "Folders outside the projects Flockdeck knows are listed on the machine it runs on, not from a window reached through the relay"

// insideKnownProject reports whether path is, or is inside, an open project or
// one on the recent list. Links are followed on both sides, so a link inside a
// project that leads out of it does not count.
func (s *Server) insideKnownProject(path string) bool {
	roots := s.knownRoots()
	if roots == nil {
		return false
	}
	real := func(p string) string { return store.MetaKey(realPath(p)) }
	target := real(path)
	for _, r := range roots {
		// A root that really lies outside the folder its own path sits in is a
		// link put where a project was, and is not what was made known.
		if !underPath(real(r), real(filepath.Dir(r))) {
			continue
		}
		rel, err := filepath.Rel(real(r), target)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// knownRoots is the root of every open project and member repo and of every
// project on the recent list. It is nil when the workspace did not answer.
func (s *Server) knownRoots() []string {
	roots, ok := ask(s, func() []string {
		out := []string{}
		for _, p := range s.ws.Projects() {
			out = append(out, p.Root)
			for _, m := range p.Members {
				out = append(out, m.Root)
			}
		}
		return out
	})
	if !ok {
		return nil
	}
	if list, err := store.Recents(); err == nil {
		for _, p := range list {
			roots = append(roots, p.Root)
		}
	}
	return roots
}

// browse lists the directories inside path so the picker can navigate the file
// system. A browser cannot give us a real directory path — the File System
// Access API hands out opaque handles — so choosing a project has to be served
// from this side.
func (s *Server) browse(c *controlClient, path, req string) {
	go func() {
		defer s.surviveFor(c, "listing a folder")
		msg := browseMsg{Type: "browse", Req: req}

		path = unquotePath(path)
		// "D:" names a drive everywhere else on Windows, but as a path it is
		// that drive's current directory -- for the drive flockdeck runs on,
		// the directory it was started in -- which is not what was meant.
		if runtime.GOOS == "windows" && len(path) == 2 && path[1] == ':' &&
			'a' <= path[0]|0x20 && path[0]|0x20 <= 'z' {
			path += `\`
		}
		if path == "" {
			if home, err := os.UserHomeDir(); err == nil {
				path = home
			} else {
				path = "."
			}
		}
		abs, err := filepath.Abs(expandHome(path))
		if err != nil {
			msg.Error = err.Error()
			c.sendJSON(msg)
			return
		}
		// A window reached through the relay is let into the folders of a project
		// Flockdeck knows and nowhere else: the listing would otherwise map the
		// whole machine for whoever holds a phone, or the relay it goes through.
		// The encrypted control socket, with its rights, sees the machine as the
		// desk does. They are looked at again for every listing.
		limited := c.remote && (c.enc == nil || !c.enc.recheck(context.Background()))
		if limited && !s.insideKnownProject(abs) {
			msg.Error = browseDeskOnly
			c.sendJSON(msg)
			return
		}
		msg.Path = abs
		// The places are the machine's own: home, Documents, drive letters, the
		// root. A window that may see only the known projects has no use for them.
		if c.enc != nil && !limited && !s.insideKnownProject(abs) {
			s.auditE2E(c, "browse", "outside-projects")
		}
		if !limited {
			msg.Places = places()
		} else {
			// A window reached through the relay has no use for the machine's own
			// places, and without any the picker has nowhere to start: it is
			// offered the projects Flockdeck knows instead.
			msg.Places = s.projectPlaces()
		}
		// The parent is filled in before the listing is attempted. A directory
		// that cannot be read — one belonging to another user, say — is exactly
		// where the picker most needs its way back out, and leaving this until
		// afterwards disabled the up control and stranded whoever walked in.
		if parent := filepath.Dir(abs); parent != abs && (!limited || s.insideKnownProject(parent)) {
			msg.Parent = parent
		}

		entries, err := readDir(abs)
		if err != nil {
			msg.Error = listingError(abs, err)
			// A path that names a file -- pasted from an editor's title bar,
			// say -- fails in the operating system's words for opening a file
			// as a folder, which never say that it is a file; on Windows they
			// say the path cannot be found. The way up is offered already.
			//
			// A folder that is not there -- a slip in a typed path -- is said
			// as opening a project says it, rather than in words that begin
			// with the call that failed and on Windows speak of a file. The
			// file is looked for first: listing one fails as "not found" there.
			switch fi, serr := os.Stat(abs); {
			case serr == nil && !fi.IsDir():
				msg.Error = filepath.Base(abs) + " is a file, not a folder. Go up to the folder it is in"
			case errors.Is(serr, fs.ErrNotExist):
				msg.Error = abs + " does not exist"
			}
			c.sendJSON(msg)
			return
		}
		msg.IsRepo = isRepoDir(abs)

		// Every folder here is found first, and only the ones that will be
		// offered are looked into: asking each whether it holds a .git is
		// most of what a listing costs.
		type found struct {
			entry os.DirEntry
			full  string
		}
		var dirs []found
		for _, e := range entries {
			name := e.Name()
			full := filepath.Join(abs, name)
			if !e.IsDir() {
				// A listing describes the entry itself, not what it leads to:
				// a symlink to a project reads as a symlink, and a Windows
				// directory junction as neither a file nor a directory. Only
				// following them says whether they are somewhere to open, so
				// everything that is not plainly a file is stat-ed -- which
				// costs nothing on entries that were about to be dropped.
				if e.Type().IsRegular() {
					continue
				}
				if fi, err := os.Stat(full); err != nil || !fi.IsDir() {
					continue
				}
			}
			dirs = append(dirs, found{e, full})
		}
		omitted := 0
		if len(dirs) > maxBrowseEntries {
			sort.Slice(dirs, func(i, j int) bool {
				return strings.ToLower(dirs[i].entry.Name()) < strings.ToLower(dirs[j].entry.Name())
			})
			omitted = len(dirs) - maxBrowseEntries
			dirs = dirs[:maxBrowseEntries]
		}
		for _, d := range dirs {
			name := d.entry.Name()
			msg.Entries = append(msg.Entries, dirEntry{
				Name:   name,
				Path:   d.full,
				IsRepo: isRepoDir(d.full),
				Hidden: strings.HasPrefix(name, ".") || hiddenOnDisk(d.entry),
			})
		}
		sort.Slice(msg.Entries, func(i, j int) bool {
			// Repositories first: they are what someone picking a project wants.
			if msg.Entries[i].IsRepo != msg.Entries[j].IsRepo {
				return msg.Entries[i].IsRepo
			}
			if msg.Entries[i].Hidden != msg.Entries[j].Hidden {
				return !msg.Entries[i].Hidden
			}
			return strings.ToLower(msg.Entries[i].Name) < strings.ToLower(msg.Entries[j].Name)
		})
		c.sendJSON(msg)
		if omitted > 0 {
			// Said, because a list that stops looks like a folder that ends.
			c.notify(fmt.Sprintf("Showing the first %d of %d folders in %s. Type a path to reach the others",
				len(msg.Entries), len(msg.Entries)+omitted, filepath.Base(abs)), false)
		}
	}()
}

// readDir lists a folder for the picker. It is a variable so a test can have a
// listing refused, which a folder cannot be made to do alike on every system
// the tests run on.
var readDir = os.ReadDir

// listingError says why a folder could not be listed. The operating system's
// own words begin with the call that failed and repeat the whole path --
// "open C:\Users\sam\private: Access is denied." -- which is its account of
// the failure rather than the picker's. A folder this user may not look into,
// the likeliest reason there is, is said as that; anything else keeps the
// system's reason, after the folder it was about.
func listingError(abs string, err error) string {
	if errors.Is(err, fs.ErrPermission) {
		return "Flockdeck is not allowed to look inside " + abs + ". Go up, or choose another folder"
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return "could not list " + abs + ": " + err.Error()
}

// maxBrowseEntries bounds how many folders one listing offers. It is a
// variable so a test can reach it with a few dozen folders.
//
// A folder can hold tens of thousands of others -- node_modules, a package
// cache, C:\Windows\WinSxS -- and every one was looked into for a .git and
// sent: measured on Windows, twenty thousand took four seconds and 2.4 MB, and
// then as many rows for the window to build, for a list nobody picks a project
// from by scrolling. Past this many the first by name are offered, and the
// path box reaches the rest.
var maxBrowseEntries = 2000

// expandHome reads a leading ~ as the home directory. That is how a path is
// written in every shell the person typing it uses, and what the folder
// browser's box is handed when one is pasted in; taken as it stands, it named
// a directory called "~" inside wherever flockdeck happened to be started.
func expandHome(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") && !strings.HasPrefix(path, "~"+string(filepath.Separator)) {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return filepath.Join(home, path[1:])
}

// unquotePath takes the spaces and one pair of quotes off a path typed or
// pasted into the picker. Windows Explorer's "Copy as path" -- the usual way
// to copy a folder's path there -- wraps it in double quotes, and a shell
// writes a path with a space in it inside single ones; neither is part of the
// name, and taken as it stood the path was looked for inside the directory
// flockdeck was started in.
func unquotePath(path string) string {
	path = strings.TrimSpace(path)
	if len(path) >= 2 && (path[0] == '"' || path[0] == '\'') && path[len(path)-1] == path[0] {
		return strings.TrimSpace(path[1 : len(path)-1])
	}
	return path
}

// isRepoDir reports whether dir is the top of a git repository. Checking for
// the .git entry directly avoids running git once per listed directory.
func isRepoDir(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return true
	}
	return false
}

// places are the shortcuts offered alongside the listing: the home directory,
// and on Windows the available drives.
func places() []dirEntry {
	var out []dirEntry
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out, dirEntry{Name: "Home", Path: home})
		// Where code usually lives, each offered only where it exists: a few
		// names people give a folder of projects, and the places the tools that
		// make one put it -- Visual Studio's source\repos, GitHub Desktop's
		// Documents\GitHub, Xcode's Developer. Those sit a folder deeper than
		// the rest, and the folder a newcomer's projects were in was not
		// offered at all.
		for _, name := range []string{"Documents", "Projects", "code", "src", "repos", "dev",
			"source/repos", "Documents/GitHub", "Documents/repos", "Developer"} {
			name = filepath.FromSlash(name)
			p := filepath.Join(home, name)
			if fi, err := os.Stat(p); err == nil && fi.IsDir() {
				out = append(out, dirEntry{Name: name, Path: p})
			}
		}
	}
	if runtime.GOOS == "windows" {
		out = append(out, driveEntries(isDir, driveWait)...)
	} else {
		out = append(out, dirEntry{Name: "/", Path: "/"})
	}
	return out
}

// driveWait is how long the listing waits for the drive letters to answer. A
// drive mapped to a share that is offline can take the length of the network
// timeout to fail a Stat, and the picker asks on every click.
const driveWait = 300 * time.Millisecond

// isDir reports whether path is a folder that can be looked at.
func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// driveEntries lists the drive letters C: to Z: that exist, asking all of
// them at once and giving up on any that has not answered within wait. A drive
// that is slow to answer is left out of this listing; the stat carries on in
// its own goroutine and ends when the system gives up on it.
func driveEntries(exists func(string) bool, wait time.Duration) []dirEntry {
	const first, last = 'C', 'Z'
	found := make([]chan bool, 0, last-first+1)
	for c := first; c <= last; c++ {
		ch := make(chan bool, 1)
		found = append(found, ch)
		go func(drive string) { ch <- exists(drive) }(string(c) + `:\`)
	}
	timeout := time.After(wait)
	expired := false
	var out []dirEntry
	for i, ch := range found {
		ok := false
		if expired {
			select {
			case ok = <-ch:
			default:
			}
		} else {
			select {
			case ok = <-ch:
			case <-timeout:
				expired = true
				select {
				case ok = <-ch:
				default:
				}
			}
		}
		if ok {
			letter := string(rune(first + rune(i)))
			out = append(out, dirEntry{Name: letter + ":", Path: letter + `:\`})
		}
	}
	return out
}

// recents answers the picker's request for previously opened projects. Which
// of them are open is the workspace's to say; the list itself is a file, read
// here like every other file a reply needs rather than on the goroutine that
// owns the workspace.
func (s *Server) recents(c *controlClient) {
	go func() {
		defer s.surviveFor(c, "reading the recent projects")
		open, ok := ask(s, func() map[string]bool {
			open := map[string]bool{}
			for _, p := range s.ws.Projects() {
				open[p.Root] = true
			}
			return open
		})
		if !ok {
			return
		}
		list, err := store.Recents()
		if err != nil {
			// A picker with nothing in it looks exactly like never having
			// opened a project before, so an unreadable list has to say so
			// rather than pass for an empty one.
			c.notify("Could not read the recent projects: "+err.Error(), true)
		}
		msg := recentsMsg{Type: "recents"}
		for _, p := range list {
			fi, err := os.Stat(p.Root)
			name := filepath.Base(p.Root)
			if p.Name != "" {
				name = p.Name
			}
			msg.Items = append(msg.Items, recentView{
				Root:     p.Root,
				Name:     name,
				Exists:   err == nil && fi.IsDir(),
				Open:     open[p.Root],
				Archived: p.Archived,
			})
		}
		c.sendJSON(msg)
	}()
}

// maxProjectPlaces is how many projects a relay window's picker starts from.
const maxProjectPlaces = 30

// projectPlaces are the open projects and the recent ones as places for the
// picker, each once, with the names redacted and cut as a relay window is sent
// any name (capName).
func (s *Server) projectPlaces() []dirEntry {
	out := []dirEntry{}
	seen := map[string]bool{}
	for _, root := range s.knownRoots() {
		key := store.MetaKey(root)
		if root == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, dirEntry{Name: capName(filepath.Base(root)), Path: root, IsRepo: true})
		if len(out) >= maxProjectPlaces {
			break
		}
	}
	return out
}
