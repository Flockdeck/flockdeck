package files

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// A Watch device reads nothing inside .git: its config and hooks can hold
// credentials that the working tree does not show.

// InGit reports whether rel under dir is git's own folder or file, or inside
// it, however it is reached. Links are followed, and files are compared as well
// as names, so a short name makes no difference.
func InGit(dir, rel string) bool {
	at, ok := resolve(filepath.Join(dir, filepath.FromSlash(rel)))
	if !ok {
		return true // too many links to know
	}
	for {
		up := filepath.Dir(at)
		if up == at {
			return false
		}
		if strings.EqualFold(strings.TrimRight(filepath.Base(at), ". "), ".git") {
			return true
		}
		if fi, err := os.Stat(at); err == nil {
			if git, err := os.Stat(filepath.Join(up, ".git")); err == nil && os.SameFile(fi, git) {
				return true
			}
		}
		at = up
	}
}

func watchMayRead(c *api.Conn, dir, rel string) error {
	if c.Role() != proto.RoleOwner && InGit(dir, rel) {
		return api.Errorf(proto.CodeForbidden, "this device can only watch, and cannot read inside .git")
	}
	return nil
}

// watchSkips is what Names and Search leave out for c.
func watchSkips(c *api.Conn, dir string) []func(string) bool {
	if c.Role() == proto.RoleOwner {
		return nil
	}
	return []func(string) bool{func(rel string) bool { return InGit(dir, rel) }}
}
