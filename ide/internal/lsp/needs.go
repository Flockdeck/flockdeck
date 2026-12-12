package lsp

import (
	"path/filepath"
	"slices"

	"github.com/jmwri/flockdeck/ide/internal/files"
)

// usedIn reports whether the folder at dir shows at its root that it holds
// the language.
func (l *language) usedIn(dir string) bool {
	return slices.ContainsFunc(l.markers, func(f string) bool { _, err := files.Size(dir, f); return err == nil })
}

// missing says the server is not installed and how to install it.
func (l *language) missing() string {
	if l.name == "typescript" {
		return l.command + " or its TypeScript is not installed. Install them with: " + l.install
	}
	return l.command + " is not installed. Install it with: " + l.install
}

// Need is a language a project holds and whether its server can run there.
// Missing says why not and what to do.
type Need struct {
	Language, Program, Missing string
}

// Needs are the languages the project at root holds, at its root or at the
// root of a repository in repos (paths below root, with forward slashes),
// each with its server found as a session would find it.
func Needs(root string, repos []string) []Need {
	dirs := []string{root}
	for _, r := range repos {
		if r != "" {
			dirs = append(dirs, filepath.Join(root, filepath.FromSlash(r)))
		}
	}
	var needs []Need
	for _, l := range languages {
		i := slices.IndexFunc(dirs, l.usedIn)
		if i < 0 {
			continue
		}
		needs = append(needs, Need{Language: l.name, Program: l.command, Missing: ready(l, dirs[i])})
	}
	return needs
}

// ready says why l's server cannot run for the checkout at dir, or nothing.
func ready(l *language, dir string) string {
	if _, ok := find(l, dir); !ok {
		return l.missing()
	}
	if l.configure != nil {
		if _, why := l.configure(dir); why != "" {
			return why
		}
	}
	return ""
}
