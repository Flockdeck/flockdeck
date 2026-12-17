package gitx

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A branch git takes, each part short enough for its ref file, still makes a
// folder name no file system holds once its slashes are dashes. The name is
// cut to fit, whole characters only, with room left to step around a taken
// one, and a short one is left as it is.
func TestAWorktreeFolderNameFitsAFolder(t *testing.T) {
	long := "feature/" + strings.Repeat("a", 200) + "/" + strings.Repeat("é", 100) + "-" + strings.Repeat("😀", 10)
	for _, branch := range []string{long, strings.Repeat("ü", 300), strings.Repeat("ab/", 120)} {
		name := worktreeName("repo", branch)
		switch {
		case len(name)+len("-99") > 255:
			t.Errorf("%d bytes for %.20q...", len(name), branch)
		case !utf8.ValidString(name):
			t.Errorf("a character was cut in %q", name)
		case strings.HasSuffix(name, "-") || strings.HasSuffix(name, "."):
			t.Errorf("%q ends in a dash or a dot", name)
		case !strings.HasPrefix(name, "repo-"):
			t.Errorf("%q lost the repository's name", name)
		}
	}
	if got := worktreeName("repo", "agent/fix-ünïcode"); got != "repo-agent-fix-ünïcode" {
		t.Errorf("a short name became %q", got)
	}
}
