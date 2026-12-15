package main

import (
	"fmt"
	"io"
	"io/fs"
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

	"github.com/jmwri/flockdeck/ide/internal/procstat"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

// A host that runs for days, in minutes: each cycle a window connects, a
// session and a terminal start and end, quick open and search are asked,
// language servers read a Go and a TypeScript file, and the window goes.
// Every SOAK_EVERY cycles (100) it writes the heap, goroutines, open handles
// and processes it holds, and the files of its state folder, and with SOAK_OUT set, heap and goroutine profiles
// at the second sample and the last. It runs only with SOAK_CYCLES set.
//
// SOAK_ONLY names the steps to run, comma-separated, of session, term,
// files, watch, checks, tests and lsp; a window connects in every cycle.
// tests runs go test every fifth cycle. The lsp step uses gopls
// and typescript-language-server if they are installed and is left out if
// not; SOAK_LSP=fake puts the tests' fake server in their place.
func TestSoak(t *testing.T) {
	cycles, _ := strconv.Atoi(os.Getenv("SOAK_CYCLES"))
	if cycles == 0 {
		t.Skip("SOAK_CYCLES is not set")
	}
	// SOAK_MEMRATE samples one allocation in that many bytes for the heap
	// profiles: 1 records every one, for finding a small object that grows.
	if rate, _ := strconv.Atoi(os.Getenv("SOAK_MEMRATE")); rate > 0 {
		runtime.MemProfileRate = rate
	}
	// SOAK_PROJECT_EVERY is how many cycles use one repository (10): the
	// host keeps 100 closed projects, and forgets those before them.
	projectEvery, _ := strconv.Atoi(os.Getenv("SOAK_PROJECT_EVERY"))
	if projectEvery <= 0 {
		projectEvery = 10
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
	state, err := os.UserConfigDir() // freshState's
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%6s %6s %9s %9s %6s %7s %5s %6s %8s", "cycle", "secs", "heapKB", "heapObjs", "gorout", "handles", "procs", "files", "stateKB")
	sample := func(i int) {
		p := procstat.Now()
		files, size := folderSize(state)
		t.Logf("%6d %6.0f %9d %9d %6d %7d %5d %6d %8d", i, time.Since(start).Seconds(), p.HeapKB, p.HeapObjects,
			p.Goroutines, p.Handles, len(descendants(os.Getpid())), files, size>>10)
		if out := os.Getenv("SOAK_OUT"); out != "" && (i == 2*every || i == cycles) {
			for name, write := range map[string]func(io.Writer) error{
				"heap":       pprof.WriteHeapProfile,
				"goroutines": func(w io.Writer) error { return pprof.Lookup("goroutine").WriteTo(w, 1) },
				"state":      func(w io.Writer) error { return listFolder(w, state) },
			} {
				if f, err := os.Create(filepath.Join(out, fmt.Sprintf("%s-%d.out", name, i))); err == nil {
					_ = write(f)
					f.Close()
				}
			}
		}
	}

	var repo proto.CheckoutParams
	var testRun, repoDir string
	for i := range cycles + 1 {
		if i%every == 0 {
			sample(i)
		}
		if i == cycles {
			break
		}
		c := h.dialUntilClosed(t)
		c.keepStreams()
		// A new repository every projectEvery cycles, the one before it closed.
		if i%projectEvery == 0 && (does("session") || does("term") || does("files") || does("watch") || does("checks") || does("tests")) {
			if repo.ProjectID != "" {
				c.call(t, "projects.close", proto.IDParams{ID: repo.ProjectID}, nil)
			}
			dir := idleRepo(t, git, filepath.Join(folders, fmt.Sprintf("r%05d", i/projectEvery)), 3, 5)
			mustWrite(t, filepath.Join(dir, "go.mod"), "module soak\n\ngo 1.22\n")
			mustWrite(t, filepath.Join(dir, ".flockdeck", "checks.json"), `{"checks":[{"name":"ok","command":"exit 0"}]}`)
			// What the watch step writes is left out of git, so that the
			// checks see a clean checkout.
			mustWrite(t, filepath.Join(dir, ".git", "info", "exclude"), "w*.txt\n")
			for _, args := range [][]string{{"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "soak"}} {
				if out, err := exec.Command(git, append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %s", args, out)
				}
			}
			repo, repoDir = c.open(t, dir), dir
			if does("checks") {
				var st proto.ChecksState
				c.call(t, "checks.get", repo, &st)
				c.call(t, "checks.allow", proto.CheckAllowParams{CheckoutParams: repo, Hash: st.Hash}, nil)
			}
			if does("tests") {
				var run proto.RunConfig
				c.call(t, "runs.save", proto.RunSaveParams{ProjectID: repo.ProjectID, Run: proto.RunConfig{Name: "tests", Command: "go test ./..."}}, &run)
				testRun = run.ID
			}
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
		if does("watch") {
			soakWatch(t, c, repo, repoDir, i)
		}
		if does("checks") {
			c.call(t, "checks.run", repo, nil)
			until(t, func() bool {
				var st proto.ChecksState
				c.call(t, "checks.get", repo, &st)
				return len(st.Runs) > 0 && !slices.ContainsFunc(st.Runs, func(r proto.CheckRun) bool { return r.Running })
			})
		}
		if does("tests") && i%5 == 0 {
			var started proto.TestStarted
			c.call(t, "tests.start", proto.TestStartParams{CheckoutParams: repo, ID: testRun, Command: "go test ./..."}, &started)
			until(t, func() bool {
				var tree proto.TestTree
				c.call(t, "tests.status", proto.ProjectParams{ProjectID: repo.ProjectID}, &tree)
				return tree.Summary.Run == started.Run && tree.Summary.State != proto.TestRunning
			})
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

// soakWatch has the window watch the checkout and list a folder of it, and
// changes a file there for the watcher to see.
func soakWatch(t *testing.T, c *testClient, repo proto.CheckoutParams, dir string, i int) {
	t.Helper()
	c.call(t, "files.watch", repo, nil)
	c.call(t, "files.tree", proto.PathParams{CheckoutParams: repo, Path: "d000"}, &proto.TreeResult{})
	_ = os.Remove(filepath.Join(dir, "d000", fmt.Sprintf("w%05d.txt", i-1)))
	mustWrite(t, filepath.Join(dir, "d000", fmt.Sprintf("w%05d.txt", i)), "changed\n")
}

// folderSize is how many files dir holds, and their bytes.
func folderSize(dir string) (files int, size int64) {
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				files, size = files+1, size+fi.Size()
			}
		}
		return nil
	})
	return files, size
}

// listFolder writes each file under dir with its bytes, for diffing two
// samples' state.
func listFolder(w io.Writer, dir string) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				rel, _ := filepath.Rel(dir, path)
				fmt.Fprintf(w, "%10d %s\n", fi.Size(), filepath.ToSlash(rel))
			}
		}
		return nil
	})
}

// until waits up to a minute for done.
func until(t *testing.T, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); !done(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("waited a minute")
		}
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
