package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNeedsAreTheLanguagesAtTheRootAndInEachRepository(t *testing.T) {
	root := t.TempDir()
	write := func(rel string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json")
	write("services/api/go.mod")
	write("notes/requirements.txt") // not a repository, so not looked at
	needs := Needs(root, []string{"services/api"})
	var got []string
	for _, n := range needs {
		got = append(got, n.Language+"="+n.Program)
	}
	want := []string{"go=gopls", "typescript=typescript-language-server"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("Needs() = %v, want %v", got, want)
	}
}
