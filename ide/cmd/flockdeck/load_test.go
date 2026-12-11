package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/procstat"
)

// TestHostLoad measures the host's memory and CPU under load: 30 sessions
// writing output steadily, a repository of 100,000 files open with its
// watcher and tree, five connections holding a large git status and its
// patches, and many sessions started and ended. It is a measurement, not a
// check, so it runs only when HOST_LOAD names the cases, comma-separated:
// output, repo, remote, churn, or all. HOST_LOAD_REPOS names a folder to keep
// the repositories in between runs; HOST_LOAD_PROFILE one for CPU, heap and
// goroutine profiles.
func TestHostLoad(t *testing.T) {
	want := os.Getenv("HOST_LOAD")
	if want == "" {
		t.Skip("set HOST_LOAD to measure the host under load")
	}
	runs := func(name string) bool { return want == "all" || strings.Contains(","+want+",", ","+name+",") }
	buildOnPath(t, map[string]string{"./testdata/chattyclaude": "claude"})
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	kept := os.Getenv("HOST_LOAD_REPOS")
	if kept == "" {
		kept = t.TempDir()
	}

	if runs("output") {
		t.Run("output", func(t *testing.T) {
			freshState(t)
			h := serveHere(t)
			repo := idleRepo(t, git, filepath.Join(kept, "small"), 10, 10)
			c := h.dial(t)
			at := c.open(t, repo)
			var ids []string
			for range 30 {
				var s proto.Session
				c.call(t, "sessions.start", proto.SessionStartParams{CheckoutParams: at, Cols: 120, Rows: 40}, &s)
				ids = append(ids, s.TermID)
			}
			time.Sleep(5 * time.Second)
			measureLoad(t, "30 sessions writing, no window attached", 20*time.Second, c)
			for _, id := range ids {
				c.call(t, "term.attach", proto.IDParams{ID: id}, nil)
			}
			time.Sleep(2 * time.Second)
			measureLoad(t, "30 sessions writing, all attached", 20*time.Second, c)
		})
	}
	if runs("repo") {
		t.Run("repo", func(t *testing.T) {
			repo := idleRepo(t, git, filepath.Join(kept, "large"), 1000, 100)
			freshState(t)
			h := serveHere(t)
			before := snapshot()
			c := h.dial(t)
			start := time.Now()
			at := c.open(t, repo)
			c.call(t, "files.watch", at, nil)
			c.call(t, "files.tree", proto.PathParams{CheckoutParams: at}, nil)
			for f := range 5 {
				c.call(t, "files.tree", proto.PathParams{CheckoutParams: at, Path: fmt.Sprintf("d%03d", f)}, nil)
			}
			c.call(t, "vcs.status", at, nil)
			t.Logf("opened, watched, listed and read the status of 100,000 files in %v", time.Since(start).Round(time.Millisecond))
			time.Sleep(10 * time.Second) // the watcher's first walk
			t.Logf("open: %s; before: %s", snapshot(), before)
			measureLoad(t, "100,000 files open and watched, idle", 20*time.Second, c)
		})
	}
	if runs("remote") {
		t.Run("remote", func(t *testing.T) {
			repo := changedRepo(t, git, filepath.Join(kept, "changed"), 100, 100)
			freshState(t)
			h := serveHere(t)
			at := h.dial(t).open(t, repo)
			before := snapshot()
			var clients []*testClient
			var digests []string
			for range 5 {
				c := h.dial(t)
				r := c.request(t, "vcs.status", at, "")
				clients, digests = append(clients, c), append(digests, r.Digest)
			}
			held := snapshot()
			if err := os.WriteFile(filepath.Join(repo, "d000", "new.go"), []byte("package d000\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			for i, c := range clients {
				start, from := time.Now(), c.received.Load()
				r := c.request(t, "vcs.status", at, digests[i])
				t.Logf("connection %d: status again in %v, %d bytes, patch %v", i, time.Since(start).Round(time.Millisecond), c.received.Load()-from, r.Patch != nil)
			}
			_ = os.Remove(filepath.Join(repo, "d000", "new.go"))
			t.Logf("5 connections holding a status of 10,000 changes: %s; before them: %s", held, before)
			profile(t, "remote")
		})
	}
	if runs("churn") {
		t.Run("churn", func(t *testing.T) {
			freshState(t)
			h := serveHere(t)
			repo := idleRepo(t, git, filepath.Join(kept, "small"), 10, 10)
			c := h.dial(t)
			at := c.open(t, repo)
			round := func(n int) {
				for range n {
					var s proto.Session
					c.call(t, "sessions.start", proto.SessionStartParams{CheckoutParams: at, Cols: 120, Rows: 40}, &s)
					c.call(t, "term.attach", proto.IDParams{ID: s.TermID}, nil)
					time.Sleep(200 * time.Millisecond)
					c.call(t, "sessions.end", proto.IDParams{ID: s.ID}, nil)
				}
				time.Sleep(3 * time.Second)
			}
			round(5)
			before := snapshot()
			round(100)
			t.Logf("after 100 more sessions started and ended: %s; after the first 5: %s", snapshot(), before)
			profile(t, "churn")
		})
	}
}

// hostState is what the host holds at a moment.
type hostState struct {
	heap       uint64 // live heap after a collection
	goroutines int
	tree       uint64 // the memory of this process and its children
}

func (s hostState) String() string {
	return fmt.Sprintf("heap after GC %d MB, %d goroutines, process tree %d MB", s.heap>>20, s.goroutines, s.tree>>20)
}

func snapshot() hostState {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return hostState{heap: m.HeapAlloc, goroutines: runtime.NumGoroutine(), tree: procstat.TreeMemory(os.Getpid())}
}

// measureLoad logs the host's CPU over d, and what the window was sent.
func measureLoad(t *testing.T, name string, d time.Duration, c *testClient) {
	t.Helper()
	stop := cpuProfile(t, name)
	cpu0, got0, wall := hostCPU(), c.received.Load(), time.Now()
	time.Sleep(d)
	cpu, got := hostCPU()-cpu0, c.received.Load()-got0
	stop()
	t.Logf("%s: host CPU %.1f%% of a core, window sent %d KB/s; %s", name, 100*cpu.Seconds()/time.Since(wall).Seconds(), got/1024/int64(d.Seconds()), snapshot())
	profile(t, name)
}

func cpuProfile(t *testing.T, name string) (stop func()) {
	dir := os.Getenv("HOST_LOAD_PROFILE")
	if dir == "" {
		return func() {}
	}
	f, err := os.Create(filepath.Join(dir, profileName(name)+".cpu.pprof"))
	if err != nil {
		t.Fatal(err)
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		t.Fatal(err)
	}
	return func() {
		pprof.StopCPUProfile()
		f.Close()
	}
}

// profile writes the heap and goroutine profiles, when asked for.
func profile(t *testing.T, name string) {
	dir := os.Getenv("HOST_LOAD_PROFILE")
	if dir == "" {
		return
	}
	for _, kind := range []string{"heap", "goroutine"} {
		f, err := os.Create(filepath.Join(dir, profileName(name)+"."+kind+".pprof"))
		if err != nil {
			t.Fatal(err)
		}
		_ = pprof.Lookup(kind).WriteTo(f, 0)
		f.Close()
	}
}

func profileName(name string) string {
	return strings.NewReplacer(" ", "-", ",", "", "/", "-").Replace(name)
}

// changedRepo is idleRepo with every file changed and not committed.
func changedRepo(t *testing.T, git, dir string, folders, files int) string {
	t.Helper()
	idleRepo(t, git, dir, folders, files)
	if _, err := os.Stat(filepath.Join(dir, ".git", "changed")); err == nil {
		return dir
	}
	for d := range folders {
		for f := range files {
			text := fmt.Sprintf("package d%03d\n\nconst F%d = %d + 1\n", d, f, f)
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("d%03d", d), fmt.Sprintf("f%03d.go", f)), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "changed"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}
