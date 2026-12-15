package files

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"testing"
)

func found(t *testing.T, dir, query string) []string {
	t.Helper()
	var out bytes.Buffer
	if err := Find(context.Background(), dir, query, &out); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		var p string
		if len(line) > 0 && json.Unmarshal(line, &p) == nil {
			got = append(got, p)
		}
	}
	return got
}

// The files git tracks come first, then the rest, each matched as the
// command box matches; a file added to git moves up at the next ask.
func TestFindSendsTrackedFilesFirst(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	put(t, dir, ".gitignore", "out/\n")
	put(t, dir, "src/Controller.ts", "")
	put(t, dir, "src/model.go", "")
	git(t, dir, "add", "-A")
	put(t, dir, "a/ctrl.ts", "")
	put(t, dir, "out/ctrl.ts", "")
	if got := found(t, dir, "CTRL"); !slices.Equal(got, []string{"src/Controller.ts", "a/ctrl.ts"}) {
		t.Errorf("found %v", got)
	}
	git(t, dir, "add", "a/ctrl.ts")
	if got := found(t, dir, "ctrl"); !slices.Equal(got, []string{"a/ctrl.ts", "src/Controller.ts"}) {
		t.Errorf("after git add, found %v", got)
	}
}
