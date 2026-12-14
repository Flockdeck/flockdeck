package vcs

import (
	"context"
	"github.com/jmwri/flockdeck/ide/proto"
	"runtime"
	"strings"
	"testing"
)

// checkPath is the one gate for client paths that reach git as pathspecs.
func TestCheckPathTable(t *testing.T) {
	t.Parallel()
	bad := []string{
		"", ".", "..", "../x", "a/../../x", "/etc/passwd", `a\b`, "a//b", "./a", "a/./b", "x\x00y",
		".git", ".git/config", ".GIT/config", "x/.Git/config", ".git./config", ".git /config", ".git...",
		"//server/share",
	}
	if runtime.GOOS == "windows" {
		bad = append(bad, "C:/Windows/win.ini", "c:foo", "a.txt:stream", "a.txt::$DATA", "NUL", "con", "COM1", "sub/nul")
	}
	for _, p := range bad {
		if err := checkPath(p); err == nil {
			t.Errorf("checkPath(%q) accepted", p)
		}
	}
	// A leading dash is a name, not a flag, because paths reach git as
	// :(literal) pathspecs on stdin.
	for _, p := range []string{"a.txt", "sub/a.txt", ".gitignore", "-rf", "--help", "a b/c"} {
		if err := checkPath(p); err != nil {
			t.Errorf("checkPath(%q): %v", p, err)
		}
		if got := literal(p); got != ":(literal)"+p {
			t.Errorf("literal(%q) = %q", p, got)
		}
	}
}

// A branch name that git would read as an option, or cannot hold, is refused
// before any worktree is made.
func TestNewWorktreeRefusesBadBranchNames(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	for _, b := range []string{
		"", "-b", "--detach", "-x", "--orphan=x", "a b", "a..b", "a~1", "a^", "a:b", "a?b", "a*b", "a[b", "a\\b",
		"@", "@{", "a.lock", "/a", "a/", "a//b", ".a", "a\nb", "a\x00b", "HEAD:x",
	} {
		_, err := NewWorktree(ctx, work, b)
		if err == nil {
			t.Errorf("branch %q accepted", b)
			continue
		}
		code(t, err, proto.CodeInvalid)
	}
	if out := git(t, work, "worktree", "list", "--porcelain"); strings.Count(out, "worktree ") != 1 {
		t.Fatalf("a worktree was made:\n%s", out)
	}
}
