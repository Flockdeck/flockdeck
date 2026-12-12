package files

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// userPath tidies a folder path a person typed or pasted, before any check is
// made on it: surrounding spaces and the double quotes that Explorer's "Copy
// as path" adds come off. On Windows, a Git Bash path such as /c/Users/x
// becomes C:\Users\x, and the drive letter is written in upper case so that
// one folder is always stored the same way. A leading ~ is the user's home
// folder, as in a shell. The result is cleaned but may still be relative;
// nothing on disk is looked at.
func userPath(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "~" || strings.HasPrefix(s, "~/") || runtime.GOOS == "windows" && strings.HasPrefix(s, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			s = home + s[1:]
		}
	}
	if runtime.GOOS == "windows" {
		s = filepath.FromSlash(s)
		// \c or \c\... is a Git Bash drive; \\server is not.
		if len(s) >= 2 && s[0] == '\\' && isLetter(s[1]) && (len(s) == 2 || s[2] == '\\') {
			s = s[1:2] + `:\` + strings.TrimPrefix(s[2:], `\`)
		}
		if len(s) >= 2 && s[1] == ':' && isLetter(s[0]) {
			s = strings.ToUpper(s[:1]) + s[1:]
		}
	}
	if s == "" {
		return s
	}
	return filepath.Clean(s)
}

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }
