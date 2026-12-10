package gitx

import (
	"path/filepath"
	"strings"
	"testing"
)

// conflictingRepo is a repository on main whose feat branch and main both edit
// README.md, with a .gitattributes that sends every file through the filter and the
// merge driver named evil. Neither is defined yet.
func conflictingRepo(t *testing.T) (dir, feat string) {
	t.Helper()
	dir = newRepo(t)
	writeIn(t, dir, ".gitattributes", "* merge=evil filter=evil\n")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "attributes")
	gitRun(t, dir, "checkout", "-q", "-b", "feat")
	// A pointer to an object that is not in this repository: Git LFS would fetch it
	// when the file is written.
	writeIn(t, dir, "obj.bin", "version https://git-lfs.github.com/spec/v1\noid sha256:"+strings.Repeat("a", 64)+"\nsize 12\n")
	feat = commitIn(t, dir, "README.md", "from feat\n", "feat")
	gitRun(t, dir, "checkout", "-q", "main")
	commitIn(t, dir, "README.md", "from main\n", "main")
	return dir, feat
}

func marker(t *testing.T) string {
	t.Helper()
	return filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
}

// installLFSFilters sets the filters as Git LFS installs them.
func installLFSFilters(t *testing.T, dir string) {
	t.Helper()
	for k, v := range map[string]string{
		"filter.lfs.clean":   "git-lfs clean -- %f",
		"filter.lfs.smudge":  "git-lfs smudge -- %f",
		"filter.lfs.process": "git-lfs filter-process",
	} {
		gitRun(t, dir, "config", k, v)
	}
}
