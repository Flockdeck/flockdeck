// Package statenotice tells an Owner window of the state files the host could
// not read and moved aside, until the person has dismissed each. What is
// pending is read from the files moved aside, so a notice outlives a restart
// of a host no window saw.
package statenotice

import (
	"context"
	"path/filepath"
	"slices"
	"sync"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/proto"
)

// seenFile lists the files moved aside that were dismissed, by their path
// under the state directory.
const seenFile = "damaged-seen.json"

// lost says what the person lost when a file was reset, by its path under the
// state directory.
var lost = map[string]string{
	"sessions.json":               "Your session list was damaged and has been reset.",
	"config.json":                 "Your project list was damaged and has been reset.",
	"roles.json":                  "Your team roles were damaged and have been reset.",
	"runs.json":                   "Your run configurations were damaged and have been reset.",
	"templates.json":              "Your live templates were damaged and have been reset.",
	"breakpoints.json":            "Your breakpoints were damaged and have been reset.",
	"providers.json":              "Your model providers were damaged and have been reset.",
	"keys.json":                   "Your API keys were damaged and have been reset.",
	"reviews.json":                "Your review drafts were damaged and have been reset.",
	"usage.json":                  "Your usage display setting was damaged and has been reset.",
	"app-notifications.json":      "Your desktop notification settings were damaged and have been reset.",
	"app-window.json":             "Where the desktop app's window opens was damaged and has been reset.",
	"app-told-still-running.json": "The desktop app's note that it keeps running when closed was damaged and has been reset.",
	"checks/state.json":           "Your allowed checks were damaged and have been reset.",
	"history/commits.json":        "The record of which session made each commit was damaged and has been reset.",
}

// Notices are the files moved aside in a state directory.
type Notices struct {
	dir string
	mu  sync.Mutex
}

// New reads the notices of the state directory dir.
func New(dir string) *Notices { return &Notices{dir: dir} }

// List is every file moved aside that was not dismissed.
func (n *Notices) List() ([]proto.StateNotice, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	aside, seen, err := n.read()
	if err != nil {
		return nil, err
	}
	list := []proto.StateNotice{}
	for _, p := range aside {
		if !slices.Contains(seen, n.rel(p)) {
			list = append(list, proto.StateNotice{Path: p, Message: message(n.rel(p))})
		}
	}
	return list, nil
}

// Dismiss marks the file at path seen. One that is not moved aside here is
// not found.
func (n *Notices) Dismiss(path string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	aside, seen, err := n.read()
	if err != nil {
		return err
	}
	if !slices.Contains(aside, path) {
		return api.Errorf(proto.CodeNotFound, "that file is not there any more")
	}
	// Those no longer there are let go, so the list does not grow.
	keep := []string{n.rel(path)}
	for _, s := range seen {
		if slices.Contains(aside, filepath.Join(n.dir, filepath.FromSlash(s))) && s != keep[0] {
			keep = append(keep, s)
		}
	}
	return statefile.Save(filepath.Join(n.dir, seenFile), keep)
}

// pending reports whether path is a file moved aside here.
func (n *Notices) pending(path string) (bool, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	aside, _, err := n.read()
	return slices.Contains(aside, path), err
}

func (n *Notices) read() (aside, seen []string, err error) {
	if aside, err = statefile.Damaged(n.dir); err != nil {
		return nil, nil, err
	}
	if _, _, err = statefile.Recover(filepath.Join(n.dir, seenFile), &seen); err != nil {
		return nil, nil, err
	}
	return aside, seen, nil
}

// rel is path under the state directory, with forward slashes.
func (n *Notices) rel(path string) string {
	r, err := filepath.Rel(n.dir, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(r)
}

// message says what was lost with the file moved aside to rel.
func message(rel string) string {
	name := statefile.Original(rel)
	if m, ok := lost[name]; ok {
		return m
	}
	return "A settings file, " + filepath.Base(name) + ", was damaged and has been reset."
}

// Register adds state.notices, state.dismiss and state.reveal. Only a caller
// at this computer may open the folder.
func Register(srv *api.Server, n *Notices, local func(context.Context) bool, show func(path string, dir bool) error) {
	srv.Handle("state.notices", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.StateNoticeList, error) {
		list, err := n.List()
		return proto.StateNoticeList{Notices: list}, err
	}))
	srv.Handle("state.dismiss", api.Func(func(_ context.Context, _ *api.Conn, p proto.StateNoticeParams) (proto.Empty, error) {
		return proto.Empty{}, n.Dismiss(p.Path)
	}))
	srv.Handle("state.reveal", api.Func(func(ctx context.Context, _ *api.Conn, p proto.StateNoticeParams) (proto.Empty, error) {
		if !local(ctx) {
			return proto.Empty{}, api.Errorf(proto.CodeForbidden, "folders can only be opened from the machine itself")
		}
		ok, err := n.pending(p.Path)
		if err != nil {
			return proto.Empty{}, err
		}
		if !ok {
			return proto.Empty{}, api.Errorf(proto.CodeNotFound, "that file is not there any more")
		}
		if err := show(p.Path, false); err != nil {
			return proto.Empty{}, api.Errorf(proto.CodeUnavailable, "%v", err)
		}
		return proto.Empty{}, nil
	}))
}
