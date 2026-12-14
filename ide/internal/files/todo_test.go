package files

import (
	"bytes"
	"context"
	"slices"
	"testing"
)

// A TODO item is one of the words, in its letter case and as a whole word,
// after a comment's start on the line. Its column is the word's, and the
// search leaves out what git ignores.
func TestTodosAreTheWordsInComments(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	put(t, dir, ".gitignore", "build/\n")
	put(t, dir, "main.go", "x := 1 // TODO: name\n"+ // 1
		"s := \"TODO in a string\"\n"+ // 2, no comment
		"// todo in lower case\n"+ // 3, other case
		"// TODOS is another word\n"+ // 4
		"/* note, FIXME later */\n"+ // 5
		" * HACK inside a block\n") // 6
	put(t, dir, "run.py", "# XXX: slow\n")
	put(t, dir, "q.sql", "select 1 -- TODO index\n")
	put(t, dir, "page.html", "<!-- FIXME -->\n")
	put(t, dir, "build/gen.go", "// TODO generated\n")
	var out bytes.Buffer
	if err := Search(context.Background(), dir, TodoQuery([]string{"TODO", "FIXME", "HACK", "XXX"}), &out); err != nil {
		t.Fatal(err)
	}
	want := []string{"main.go:1:11", "main.go:5:10", "main.go:6:4", "page.html:1:6", "q.sql:1:13", "run.py:1:3"}
	got := hits(t, out.Bytes())
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("hits %v, want %v", got, want)
	}

	// The words are the setting's.
	out.Reset()
	if err := Search(context.Background(), dir, TodoQuery([]string{"todo"}), &out); err != nil {
		t.Fatal(err)
	}
	if got := hits(t, out.Bytes()); !slices.Equal(got, []string{"main.go:3:4"}) {
		t.Errorf("with todo: %v", got)
	}
}
