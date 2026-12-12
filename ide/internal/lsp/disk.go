package lsp

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

// What a server is told of files changed on disk: by the file watcher as it
// sees them, and by the tick's look (see scan) for everything else.

// fileChange is one file of workspace/didChangeWatchedFiles.
type fileChange struct {
	URI  string `json:"uri"`
	Type int    `json:"type"`
}

const (
	fileCreated = 1
	fileChanged = 2
	fileDeleted = 3
)

// listing is where the files of a checkout are, as git listed them: each
// folder holding one, or holding a folder that does, with the names it held
// then, and in each the files of the server's language.
type listing struct {
	entries map[string][]string // folder to the names in it, sorted
	watched map[string][]string // folder to its files the server watches
}

// list lists the files of the checkout at dir, leaving out what git ignores.
func list(ctx context.Context, dir string, l *language) (*listing, error) {
	names, err := files.Names(ctx, dir)
	if err != nil {
		return nil, err
	}
	x := &listing{entries: map[string][]string{}, watched: map[string][]string{}}
	for _, p := range names.Paths {
		folder := path.Dir(p)
		if watched(l, p) {
			x.watched[folder] = append(x.watched[folder], path.Base(p))
		}
		for f := folder; ; f = path.Dir(f) {
			if _, ok := x.entries[f]; ok {
				break
			}
			x.entries[f] = nil
			if f == "." {
				break
			}
		}
	}
	for f := range x.entries {
		x.entries[f] = entryNames(dir, f)
	}
	return x, nil
}

// look reads each folder of the listing once and returns the modification
// time of each file the server watches, or nil when a folder gained or lost
// an entry since it was listed: what came or went is then listed again, as
// git may ignore it.
func (x *listing) look(dir string, l *language) map[string]time.Time {
	now := map[string]time.Time{}
	for f, was := range x.entries {
		entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			return nil // the folder went: list again
		}
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		if !slices.Equal(names, was) {
			return nil
		}
		for _, name := range x.watched[f] {
			i, ok := slices.BinarySearch(names, name)
			if !ok {
				return nil
			}
			// The entry's own information, which Windows gives with the
			// listing; elsewhere it is one lstat.
			if fi, err := entries[i].Info(); err == nil && fi.Mode().IsRegular() {
				now[path.Join(f, name)] = fi.ModTime()
			}
		}
	}
	return now
}

// entryNames is the sorted names in folder f of dir; nil when it cannot be read.
func entryNames(dir, f string) []string {
	entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(f)))
	if err != nil {
		return nil
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return names
}

// FilesChanged tells each running server of the checkout what the file
// watcher saw change, as it sees it, rather than at the tick's next look.
// The look still finds what the watcher cannot see.
func (m *Manager) FilesChanged(e proto.FilesChanged) {
	m.mu.Lock()
	var of []*server
	for _, s := range m.servers {
		if s.params == e.CheckoutParams && s.state == proto.LSPRunning {
			of = append(of, s)
		}
	}
	m.mu.Unlock()
	for _, s := range of {
		m.told(s, e.Paths)
	}
}

// told tells s of the files of paths it watches, from what is on disk now.
func (m *Manager) told(s *server, paths []string) {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	if s.seen == nil {
		return // not looked at yet: the first look tells it nothing either
	}
	changes := []fileChange{}
	for _, p := range paths {
		if !watched(s.lang, p) {
			continue
		}
		before, had := s.seen[p]
		fi, err := os.Lstat(filepath.Join(s.dir, filepath.FromSlash(p)))
		switch {
		case err == nil && fi.Mode().IsRegular() && !had:
			changes = append(changes, fileChange{s.uri(p), fileCreated})
			s.seen[p] = fi.ModTime()
		case err == nil && fi.Mode().IsRegular() && !before.Equal(fi.ModTime()):
			changes = append(changes, fileChange{s.uri(p), fileChanged})
			s.seen[p] = fi.ModTime()
		case err != nil && had:
			changes = append(changes, fileChange{s.uri(p), fileDeleted})
			delete(s.seen, p)
		}
	}
	if len(changes) == 0 {
		return
	}
	s.quiet = 0
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.state == proto.LSPRunning {
		s.run.rpc.notify("workspace/didChangeWatchedFiles", map[string]any{"changes": changes})
	}
}
