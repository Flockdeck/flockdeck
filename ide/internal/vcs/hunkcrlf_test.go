package vcs

import (
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A file with Windows line endings keeps them through staging, unstaging and
// reverting a hunk or picked lines, committed as they are and with git
// turning them to LF in the index (core.autocrlf, the Windows installer's
// default).
func TestHunksOfAFileWithWindowsLineEndings(t *testing.T) {
	t.Parallel()
	for _, autocrlf := range []string{"false", "true"} {
		t.Run("autocrlf="+autocrlf, func(t *testing.T) {
			t.Parallel()
			work, _ := repos(t)
			git(t, work, "config", "core.autocrlf", autocrlf)
			// What the index holds: CRLF as written, or LF once git has turned it.
			eol := "\r\n"
			if autocrlf == "true" {
				eol = "\n"
			}
			index := func(lines ...string) string { return strings.Join(lines, eol) }

			write(t, work, "f.txt", "a\r\nb\r\nc\r\n")
			commitAll(t, work, "abc")
			write(t, work, "f.txt", "A\r\nB\r\nc\r\nd\r\n")
			if err := lineHunk(t, work, "f.txt", proto.HunkStage, Unstaged, old(1), now(1), now(4)); err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimRight(git(t, work, "show", ":f.txt"), "\r\n"); got != index("A", "b", "c", "d") {
				t.Fatalf("staged %q", got)
			}
			if err := lineHunk(t, work, "f.txt", proto.HunkUnstage, Staged, now(4)); err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimRight(git(t, work, "show", ":f.txt"), "\r\n"); got != index("A", "b", "c") {
				t.Fatalf("after unstaging d, staged %q", got)
			}
			if err := lineHunk(t, work, "f.txt", proto.HunkRevert, Unstaged, old(2), now(2)); err != nil {
				t.Fatal(err)
			}
			if got := read(t, work, "f.txt"); got != "A\r\nb\r\nc\r\nd\r\n" {
				t.Errorf("after reverting B the file is %q", got)
			}
			if err := hunk(t, work, "f.txt", proto.HunkStage, Unstaged, 0); err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimRight(git(t, work, "show", ":f.txt"), "\r\n"); got != index("A", "b", "c", "d") {
				t.Errorf("after staging the whole hunk, staged %q", got)
			}
			if got := read(t, work, "f.txt"); got != "A\r\nb\r\nc\r\nd\r\n" {
				t.Errorf("staging changed the file to %q", got)
			}
		})
	}
}
