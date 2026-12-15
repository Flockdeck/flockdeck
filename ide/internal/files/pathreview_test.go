package files

import (
	"runtime"
	"strings"
	"testing"
)

// The inputs the T373 path review tried against clean and cleanChange. Each is a
// path a client could send; none may name anything outside the project or git's
// own files.
func TestCleanRefusesWhatTheReviewTried(t *testing.T) {
	t.Parallel()
	everywhere := []string{
		"../x", "a/../../x", "/etc/passwd", `..\x`, "x\x00y", "..", "../",
		"//server/share/x", `\\server\share\x`, `\\?\C:\Windows\win.ini`, "a\\b",
	}
	windows := []string{
		"C:/Windows/win.ini", "C:", "c:foo", "a.txt:stream", "a.txt::$DATA", ".git::$INDEX_ALLOCATION",
		"sub/a.txt:stream", "NUL", "nul", "con", "CONIN$", "CONOUT$", "COM1", "LPT1", "COM\u00b9", "sub/nul",
		// Windows drops a trailing dot or space, so these name another file.
		"a.txt.", "a.txt ", "dir./x", "dir /x", "...", "a/.../b",
		// Characters no Windows name may hold.
		"a*b", "a?b", "a<b", "a>b", "a|b", `a"b`, "sub/.. *0", "a\x01b",
	}
	bad := everywhere
	if runtime.GOOS == "windows" {
		bad = append(bad, windows...)
	}
	for _, p := range bad {
		if c, err := Clean(p); err == nil {
			t.Errorf("Clean(%q) = %q, want a refusal", p, c)
		}
	}
	// A name Windows keeps for a device is refused as that, not as a path
	// outside the project.
	if runtime.GOOS == "windows" {
		for _, p := range []string{"CON", "sub/nul", "CONOUT$", "COM1"} {
			if _, err := Clean(p); err == nil || !strings.Contains(err.Error(), "for a device") {
				t.Errorf("Clean(%q): %v", p, err)
			}
		}
	}
	for _, p := range []string{"a.txt", "sub/a.txt", "a/./b", "", ".", ".gitignore", "a/.github/x"} {
		if _, err := Clean(p); err != nil {
			t.Errorf("Clean(%q): %v", p, err)
		}
	}
}

// Changing anything of git's own is refused in every spelling Windows and
// macOS treat as the same name.
func TestCleanChangeRefusesGitsOwnFiles(t *testing.T) {
	t.Parallel()
	for _, p := range []string{
		".git", ".GIT/config", ".Git/hooks/pre-commit", "a/.git/config", "a/.GIT", ".git./config",
		".git /config", ".git.", ".git...", "git~1/config", "GIT~1", "a/./../.git/config", ".git/",
		".git/hooks/../config",
	} {
		if c, err := cleanChange(p); err == nil {
			t.Errorf("cleanChange(%q) = %q, want a refusal", p, c)
		}
	}
	for _, p := range []string{"", ".", "./", "a/.."} {
		if c, err := cleanChange(p); err == nil {
			t.Errorf("cleanChange(%q) = %q: the project itself may not be changed", p, c)
		}
	}
	for _, p := range []string{"a.txt", ".gitignore", ".gitattributes", "x/.github/workflows/ci.yml", "git/x", "git~2", "not.git/x"} {
		if _, err := cleanChange(p); err != nil {
			t.Errorf("cleanChange(%q): %v", p, err)
		}
	}
}
