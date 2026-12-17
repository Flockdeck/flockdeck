package gitx

import (
	"fmt"
	"strings"
	"testing"
)

// writeInPieces writes text to r in pieces of n bytes, so that lines are
// split across writes, as a pipe splits them.
func writeInPieces(r *statusLines, text string, n int) {
	for len(text) > 0 {
		k := min(n, len(text))
		r.Write([]byte(text[:k]))
		text = text[k:]
	}
	r.end()
}

// A status naming more files than a key is made for is counted whole, and
// not held: a checkout with a folder of new files nothing ignores is
// megabytes of output, read for every worktree listed.
func TestAStatusOfManyFilesIsCountedAndNotHeld(t *testing.T) {
	var b strings.Builder
	b.WriteString("# branch.oid 0123456789abcdef0123456789abcdef01234567\n# branch.head main\n")
	b.WriteString("1 .M N... 100644 100644 100644 0123 4567 changed.go\n")
	for i := range 3 * MaxSnapshotFiles {
		fmt.Fprintf(&b, "? node_modules/package-%d/index.js\n", i)
	}
	r := &statusLines{keep: true}
	writeInPieces(r, b.String(), 7)
	if r.st.Untracked != 3*MaxSnapshotFiles || r.st.Dirty != 1 || r.st.Branch != "main" || r.st.Head != "0123456" {
		t.Errorf("read %+v", r.st)
	}
	if r.keep || r.kept.Len() != 0 || cap(r.partial) > 1<<10 {
		t.Errorf("held %d bytes kept and %d of a line", r.kept.Len(), cap(r.partial))
	}
	if r.String() == "" {
		t.Error("says git wrote nothing")
	}
}

// A status of few enough files is kept as git wrote it, byte for byte, for
// its key, however the pipe split it; one without a final newline too.
func TestAStatusOfFewFilesIsKeptForItsKey(t *testing.T) {
	text := "# branch.oid 0123456789abcdef0123456789abcdef01234567\r\n# branch.head main\n? new file.txt\n1 .M N... 100644 100644 100644 0123 4567 a.go"
	for _, n := range []int{1, 5, len(text)} {
		r := &statusLines{keep: true}
		writeInPieces(r, text, n)
		if !r.keep || r.kept.String() != text {
			t.Errorf("in pieces of %d: kept %q", n, r.kept.String())
		}
		if r.st.Untracked != 1 || r.st.Dirty != 1 {
			t.Errorf("in pieces of %d: read %+v", n, r.st)
		}
	}
}
