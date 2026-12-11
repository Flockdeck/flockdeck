package lsp

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// An npm shim runs bare programs (node). A checkout that has one of that name
// must not have it run.
func TestAShimDoesNotRunAProgramTheCheckoutBrought(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows looks for a program in the working folder")
	}
	t.Setenv("NoDefaultCurrentDirectoryInExePath", "")
	os.Unsetenv("NoDefaultCurrentDirectoryInExePath")
	bin := t.TempDir()
	shim := filepath.Join(bin, "server.cmd")
	// The shim finds nothing named probetool on PATH, so only the checkout's would run.
	if err := os.WriteFile(shim, []byte("@echo off\r\ncall probetool\r\necho done>\""+filepath.Join(bin, "done")+"\"\r\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, Options{Program: func(string, string) (string, []string, bool) { return shim, nil, true }})
	r.write("probetool.cmd", "@echo ran>\""+filepath.Join(bin, "ran")+"\"\r\n")
	r.sync("main.go", "x")
	until(t, "the shim to finish", func() bool {
		_, err := os.Stat(filepath.Join(bin, "done"))
		return err == nil
	})
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(bin, "ran")); err == nil {
		t.Fatal("the checkout's probetool.cmd ran")
	}
}

func TestATypeScriptServerWithoutItsTypeScriptIsMissing(t *testing.T) {
	bin := t.TempDir()
	name := "typescript-language-server"
	if runtime.GOOS == "windows" {
		name += ".cmd"
	}
	if err := os.WriteFile(filepath.Join(bin, name), []byte("x"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	checkout := t.TempDir()
	l := languageNamed("typescript")
	if p, ok := find(l, checkout); ok {
		t.Fatal("would start", p, "and let it take the project's TypeScript")
	}
	lib := filepath.Join(bin, "node_modules", "typescript", "lib")
	if runtime.GOOS != "windows" {
		lib = filepath.Join(bin, "..", "typescript", "lib")
	}
	if err := os.MkdirAll(lib, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "tsserver.js"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := find(l, checkout); !ok {
		t.Fatal("not found with its TypeScript")
	}
}

// A PATH folder outside the checkout that is a link into it still brings a
// program from the checkout, and is refused as the Python interpreter is.
func TestAServerReachedThroughALinkIntoTheCheckoutIsRefused(t *testing.T) {
	checkout := t.TempDir()
	inner := filepath.Join(checkout, "tools")
	name := "probe-server"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.MkdirAll(inner, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inner, name), []byte("x"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "bin")
	if err := os.Symlink(inner, link); err != nil {
		// Windows makes a junction without the symlink privilege.
		if runtime.GOOS != "windows" || exec.Command("cmd", "/c", "mklink", "/J", link, inner).Run() != nil {
			t.Skip("no links here:", err)
		}
	}
	t.Setenv("PATH", link)
	if p, ok := find(&language{name: "probe", command: "probe-server"}, checkout); ok {
		t.Fatal("would start", p, "from the checkout")
	}
}

// A language server's edit is applied by the client without asking again, so
// one that writes into .git (a hook, say), makes, moves or deletes a file, or
// reaches outside the checkout is refused whole, even beside edits that are
// fine.
func TestAnEditIntoGitOrOfFilesIsRefusedWhole(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"main.go", ".git/hooks/pre-commit"} {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	uri := func(p string) string { return toURI(filepath.Join(dir, filepath.FromSlash(p))) }
	edit := `[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"newText":"y"}]`
	fine := `"` + uri("main.go") + `":` + edit
	doc := func(kind, p string) string {
		return `{"kind":"` + kind + `","textDocument":{"uri":"` + uri(p) + `"},"edits":` + edit + `}`
	}
	outside := toURI(filepath.Join(t.TempDir(), "other.go"))
	for name, raw := range map[string]string{
		"changes into .git":  `{"changes":{` + fine + `,"` + uri(".git/hooks/pre-commit") + `":` + edit + `}}`,
		"changes outside":    `{"changes":{` + fine + `,"` + outside + `":` + edit + `}}`,
		"document into .git": `{"documentChanges":[` + doc("", "main.go") + `,` + doc("", ".git/hooks/pre-commit") + `]}`,
		"create":             `{"documentChanges":[` + doc("", "main.go") + `,` + doc("create", "new.go") + `]}`,
		"rename":             `{"documentChanges":[` + doc("rename", "main.go") + `]}`,
		"delete":             `{"documentChanges":[` + doc("delete", "main.go") + `]}`,
	} {
		var e workspaceEdit
		if err := json.Unmarshal([]byte(raw), &e); err != nil {
			t.Fatal(name, err)
		}
		if got, ok := fileEdits(dir, &e); ok || got != nil {
			t.Errorf("%s: %+v, %v", name, got, ok)
		}
	}
	var e workspaceEdit
	if err := json.Unmarshal([]byte(`{"changes":{`+fine+`}}`), &e); err != nil {
		t.Fatal(err)
	}
	if got, ok := fileEdits(dir, &e); !ok || len(got) != 1 || got[0].Path != "main.go" {
		t.Errorf("an edit of main.go: %+v, %v", got, ok)
	}
}
