package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

// A host that runs for days, in minutes: each cycle a window connects, a
// session and a terminal start and end, quick open and search are asked,
// language servers read a Go and a TypeScript file, and the window goes.
// Every SOAK_EVERY cycles (100) it writes the heap, goroutines, open handles
// and processes it holds, and with SOAK_OUT set, heap and goroutine profiles
// at the second sample and the last. It runs only with SOAK_CYCLES set.
//
// SOAK_ONLY names the steps to run, comma-separated, of session, term,
// files and lsp; a window connects in every cycle. The lsp step uses gopls
// and typescript-language-server if they are installed and is left out if
// not; SOAK_LSP=fake puts the tests' fake server in their place.
func TestSoak(t *testing.T) {
	cycles, _ := strconv.Atoi(os.Getenv("SOAK_CYCLES"))
	if cycles == 0 {
		t.Skip("SOAK_CYCLES is not set")
	}
	every, _ := strconv.Atoi(os.Getenv("SOAK_EVERY"))
	if every <= 0 {
		every = 100
	}
	only := strings.Split(os.Getenv("SOAK_ONLY"), ",")
	does := func(step string) bool { return only[0] == "" || slices.Contains(only, step) }
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	freshState(t)
	t.Setenv("CHATTY_EVERY", "20ms")
	programs := map[string]string{"./testdata/chattyclaude": "claude", "./testdata/idleclaude": "pwsh"}
	fakeLSP := os.Getenv("SOAK_LSP") == "fake"
	if fakeLSP {
		programs["../../internal/lsp/testdata/fakels"] = "gopls"
	}
	buildOnPath(t, programs)
	if does("lsp") {
		if fakeLSP {
			fakeTypeScriptServer(t)
		}
		if !hasLanguageServer() {
			t.Log("no gopls or typescript-language-server: the lsp step is left out")
			does = func(step string) bool { return step != "lsp" && (only[0] == "" || slices.Contains(only, step)) }
		}
	}
	h := serveHere(t)
	folders := t.TempDir()

	start := time.Now()
	t.Logf("%6s %6s %9s %9s %6s %7s %5s", "cycle", "secs", "heapKB", "heapObjs", "gorout", "handles", "procs")
	sample := func(i int) {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		t.Logf("%6d %6.0f %9d %9d %6d %7d %5d", i, time.Since(start).Seconds(), m.HeapInuse>>10, m.HeapObjects,
			runtime.NumGoroutine(), openHandles(), len(descendants(os.Getpid())))
		if out := os.Getenv("SOAK_OUT"); out != "" && (i == 2*every || i == cycles) {
			for name, write := range map[string]func(io.Writer) error{
				"heap":       pprof.WriteHeapProfile,
				"goroutines": func(w io.Writer) error { return pprof.Lookup("goroutine").WriteTo(w, 1) },
			} {
				if f, err := os.Create(filepath.Join(out, fmt.Sprintf("%s-%d.out", name, i))); err == nil {
					_ = write(f)
					f.Close()
				}
			}
		}
	}

	var repo proto.CheckoutParams
	for i := range cycles + 1 {
		if i%every == 0 {
			sample(i)
		}
		if i == cycles {
			break
		}
		c := h.dialUntilClosed(t)
		c.keepStreams()
		// A new repository every 10 cycles, the one before it closed.
		if i%10 == 0 && (does("session") || does("term") || does("files")) {
			if repo.ProjectID != "" {
				c.call(t, "projects.close", proto.IDParams{ID: repo.ProjectID}, nil)
			}
			repo = c.open(t, idleRepo(t, git, filepath.Join(folders, fmt.Sprintf("r%05d", i/10)), 3, 5))
		}
		var s proto.Session
		if does("session") {
			c.call(t, "sessions.start", proto.SessionStartParams{CheckoutParams: repo, Cols: 100, Rows: 30}, &s)
			c.call(t, "term.attach", proto.IDParams{ID: s.TermID}, nil)
		}
		var term proto.Terminal
		if does("term") {
			c.call(t, "term.open", proto.TermOpenParams{CheckoutParams: repo, Cols: 80, Rows: 24}, &term)
			c.call(t, "term.attach", proto.IDParams{ID: term.ID}, nil)
		}
		if does("files") {
			var res proto.StreamResult
			c.call(t, "files.find", proto.FindParams{CheckoutParams: repo, Query: []string{"d", "d0", "d00", "d001f"}[i%4]}, &res)
			c.stream(t, res.Stream)
			if i%5 == 0 {
				c.call(t, "files.search", proto.SearchParams{CheckoutParams: repo, Query: fmt.Sprintf("F%d", i%5)}, &res)
				c.stream(t, res.Stream)
				c.call(t, "files.names", repo, &proto.NamesResult{})
				c.call(t, "vcs.status", repo, &proto.StatusResult{})
			}
		}
		if does("lsp") {
			soakLanguageServers(t, c, filepath.Join(folders, fmt.Sprintf("l%05d", i)))
		}
		time.Sleep(30 * time.Millisecond)
		if does("term") {
			c.call(t, "term.close", proto.IDParams{ID: term.ID}, nil)
		}
		if does("session") {
			c.call(t, "sessions.end", proto.IDParams{ID: s.ID}, nil)
		}
		c.close()
	}
}

// soakLanguageServers opens a Go project and a TypeScript project in dir,
// has a server read a file of each, and closes both.
func soakLanguageServers(t *testing.T, c *testClient, dir string) {
	t.Helper()
	for _, f := range []struct{ project, file, text string }{
		{"go", "main.go", "package main\n\nfunc main() {}\n"},
		{"ts", "app.ts", "export const answer = 42;\n"},
	} {
		folder := filepath.Join(dir, f.project)
		mustWrite(t, filepath.Join(folder, f.file), f.text)
		if f.project == "go" {
			mustWrite(t, filepath.Join(folder, "go.mod"), "module soak\n\ngo 1.22\n")
		}
		at := c.open(t, folder)
		path := proto.PathParams{CheckoutParams: at, Path: f.file}
		var synced proto.LSPSyncResult
		c.call(t, "lsp.sync", proto.LSPSyncParams{PathParams: path, Text: f.text}, &synced)
		if synced.Server.Language == "" {
			t.Fatalf("no server read %s", f.file)
		}
		_, _ = c.send("lsp.symbols", path, "")
		c.call(t, "lsp.close", path, nil)
		c.call(t, "projects.close", proto.IDParams{ID: at.ProjectID}, nil)
	}
}

// hasLanguageServer says whether both servers the lsp step needs are on PATH.
func hasLanguageServer() bool {
	for _, name := range []string{"gopls", "typescript-language-server"} {
		if _, err := exec.LookPath(name); err != nil {
			return false
		}
	}
	return true
}

// fakeTypeScriptServer puts the fake language server on PATH as
// typescript-language-server, with the TypeScript library the host looks
// for beside it.
func fakeTypeScriptServer(t *testing.T) {
	t.Helper()
	// buildOnPath takes each program once: this is the second name of one.
	exe := testiso.Program(t, "../../internal/lsp/testdata/fakels", "typescript-language-server")
	mustWrite(t, filepath.Join(filepath.Dir(exe), "node_modules", "typescript", "lib", "tsserver.js"), "")
	t.Setenv("PATH", filepath.Dir(exe)+string(os.PathListSeparator)+os.Getenv("PATH"))
}
