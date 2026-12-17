package gitx

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// commitHooks are the hooks that run before a commit is made and can stop it.
var commitHooks = []string{"pre-commit", "prepare-commit-msg", "commit-msg"}

// CommitHooks reports whether the repository at dir has a hook that can stop
// a commit, in core.hooksPath when that is set and in its hooks folder when
// not. Off Windows, git runs only a hook that may be executed.
func CommitHooks(ctx context.Context, dir string) bool {
	folder, ok := hooksFolder(ctx, dir)
	if !ok {
		return false
	}
	for _, name := range commitHooks {
		fi, err := os.Stat(filepath.Join(folder, name))
		if err == nil && fi.Mode().IsRegular() && (runtime.GOOS == "windows" || fi.Mode()&0o111 != 0) {
			return true
		}
	}
	return false
}

// hooksFolder is where git looks for the hooks of the repository at dir.
func hooksFolder(ctx context.Context, dir string) (string, bool) {
	// The commands here carry a core.hooksPath that points nowhere (see
	// noHooks), so the setting is read with its scopes, and that one, the
	// command line's, is left out.
	set := ""
	if out, _, err := runCapture(ctx, commandTimeout, dir, "config", "--get-all", "--show-scope", "core.hooksPath"); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			if scope, value, ok := strings.Cut(line, "\t"); ok && scope != "command" {
				set = value
			}
		}
	}
	if set != "" {
		if filepath.IsAbs(set) {
			return set, true
		}
		// A relative hooks path is taken from the top of the working tree.
		top, _, err := runCapture(ctx, commandTimeout, dir, "rev-parse", "--show-toplevel")
		if err != nil {
			return "", false
		}
		return filepath.Join(strings.TrimSpace(top), set), true
	}
	common, _, err := runCapture(ctx, commandTimeout, dir, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", false
	}
	folder := strings.TrimSpace(common)
	if !filepath.IsAbs(folder) {
		folder = filepath.Join(dir, folder)
	}
	return filepath.Join(folder, "hooks"), true
}
