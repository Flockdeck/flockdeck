package gitx

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// A repository's own configuration (.git/config, and config.worktree of a linked
// worktree) is written by whoever works in the checkout, and an agent works there.
// A merge reads trees and writes files and commits, and several settings make git
// run a program of the repository's choosing while it does: a merge driver on a
// content conflict, a clean, smudge or process filter when a file is written, and a
// signing program when a commit is made. Git LFS's filter is let through, but not
// the settings that make it run a program of the repository's choosing while it
// downloads (any lfs.* key but plain data, a credential helper, an ask-pass, an ssh
// or proxy command). Hooks are turned off for every command (see configFor).
// UnsafeWriteConfig refuses these before a branch is checked out, merged,
// rebased, cherry-picked or stashed; UnsafeReadConfig refuses the ones a read
// runs.
//
// The person's own configuration, global and system, is not looked at: it is theirs.

// lfsData are the keys of Git LFS that are only data, which Git LFS and `git lfs
// install --local` write. The filter is let through, so every other lfs.* key is
// refused: an extension, a custom transfer agent or anything added later runs a
// program, and an unknown key fails closed.
var lfsData = regexp.MustCompile(`^lfs\.(repositoryformatversion|url|pushurl|concurrenttransfers|fetchinclude|fetchexclude|locksverify|setlockablereadonly|activitytimeout|dialtimeout|keepalive|tlstimeout|[a-z][a-z0-9+.-]*://.*\.(access|locksverify))$`)

// cleanKey is a configuration key as it can be shown: the subsection of a key is
// whatever the repository's config says, so control, bidirectional and other format
// characters are removed and the length is limited.
func cleanKey(k string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, clean(k, 200))
}

// configEntries lists the keys and values of dir's repository-local and worktree
// configuration that match the regular expression. An error means the configuration
// could not be read, which callers must treat as not safe.
//
// git is asked once for every key either check looks at, and the answer is
// kept with the files it was read from (see configKept), so it is asked again
// only once one of them has changed.
func configEntries(ctx context.Context, dir, pattern string) ([][2]string, error) {
	all, err := keptConfig(ctx, dir)
	if err != nil {
		return nil, err
	}
	re, err := regexp.Compile("(?s)" + pattern) // git's . matches a newline in a subsection
	if err != nil {
		return nil, err
	}
	var entries [][2]string
	for _, e := range all {
		if re.MatchString(e[0]) {
			entries = append(entries, e)
		}
	}
	return entries, nil
}

// askedKeys are every key a check looks at, and the one every repository's
// configuration has, whose origin says which file git read.
const askedKeys = "(" + unsafeWriteKeys + ")|" + worktreeConfigKey + "|" + formatVersionKey

const formatVersionKey = `^core\.repositoryformatversion$`

// readConfigEntries asks git for askedKeys in dir's local configuration, and
// in config.worktree when the local configuration turns it on, as git itself
// does (without it, --worktree is --local). files are the configuration files
// read, or nil when they are not all known, and then nothing is kept.
func readConfigEntries(ctx context.Context, dir string) (entries [][2]string, files []string, err error) {
	perWorktree := false
	files = []string{}
	for _, scope := range []string{"--local", "--worktree"} {
		if scope == "--worktree" && !perWorktree {
			break
		}
		out, _, err := runCapture(ctx, commandTimeout, dir, "config", scope, "--show-origin", "-z", "--get-regexp", askedKeys)
		if err != nil {
			if exitCode(err) == 1 {
				files = nil // no key, so no origin: which file was read is not known
				continue
			}
			return nil, nil, fmt.Errorf("the repository's configuration could not be read: %w", err)
		}
		fields := strings.Split(out, "\x00")
		origin := ""
		for i := 0; i+1 < len(fields); i += 2 {
			from, entry := fields[i], fields[i+1]
			if p, ok := strings.CutPrefix(from, "file:"); ok && origin == "" {
				origin = p
			}
			key, value, _ := strings.Cut(entry, "\n")
			switch {
			case key == "", key == "core.repositoryformatversion":
			case key == "extensions.worktreeconfig":
				perWorktree = perWorktree || scope == "--local" && isTrue(value)
			default:
				entries = append(entries, [2]string{key, value})
			}
		}
		if scope == "--worktree" && origin == "" {
			files = nil
		}
		if files != nil && origin != "" {
			origin = filepath.FromSlash(origin)
			if !filepath.IsAbs(origin) {
				origin = filepath.Join(dir, origin)
			}
			origin = filepath.Clean(origin)
			files = append(files, origin)
		}
	}
	return entries, files, nil
}

// worktreeConfigKey is the setting that makes git read config.worktree.
const worktreeConfigKey = `^extensions\.worktreeconfig$`

// isTrue is git's reading of a boolean that is set to true, with the spellings it
// accepts. A key with no value is true too.
func isTrue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "true", "yes", "on", "1":
		return true
	}
	return false
}

// allowedConfig says whether a key that matched is one the repository may have:
// the standard filters of Git LFS and the plain data keys of Git LFS.
func allowedConfig(key, value string) bool {
	if strings.HasPrefix(key, "filter.") && StandardLFSFilter(key, strings.TrimSpace(value)) {
		return true
	}
	return lfsData.MatchString(key)
}
