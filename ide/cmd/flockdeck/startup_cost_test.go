package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx/gitxtest"
)

// TestStartupCost measures how long serve takes to answer a hello and then
// every read a window sends for its first screen, with state directories from
// empty to 20 projects (5 of them folders of 4 repositories), 30 saved
// sessions and a long local history. It is a measurement, not a check, so it
// runs only when STARTUP_COST is set.
func TestStartupCost(t *testing.T) {
	if os.Getenv("STARTUP_COST") == "" {
		t.Skip("set STARTUP_COST to measure how long the host takes to start")
	}
	cases := []startupState{
		{}, {projects: 10, sessions: 30},
		{projects: 20, multi: 5, sessions: 30, history: 50000, uploads: true},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%dp-%dm-%ds-%dh-%v", c.projects, c.multi, c.sessions, c.history, c.uploads), func(t *testing.T) {
			open, repos := c.seed(t)
			var c2 *testClient
			var slowest string
			var listening, hello, first time.Duration
			spans := gittest.Spans(t, func() {
				start := time.Now()
				h := serveHere(t)
				listening = time.Since(start)
				c2 = h.dial(t)
				hello = time.Since(start)
				slowest = c2.firstScreen(t, open, repos)
				first = time.Since(start)
			})
			t.Logf("listening after %v, hello after %v, first screen after %v with %d git runs, at most %d at once; slowest reads: %s",
				listening.Round(time.Millisecond), hello.Round(time.Millisecond), first.Round(time.Millisecond), len(spans), mostAtOnce(spans), slowest)
			// The same reads once the host has settled, to tell what start-up
			// itself costs from what the reads always cost.
			time.Sleep(5 * time.Second)
			again := time.Now()
			slowest = c2.firstScreen(t, open, repos)
			t.Logf("settled: first screen in %v; slowest reads: %s", time.Since(again).Round(time.Millisecond), slowest)
		})
	}
}

// mostAtOnce is the most of spans that ran at the same time.
func mostAtOnce(spans []gittest.Span) int {
	most := 0
	for _, s := range spans {
		n := 0
		for _, o := range spans {
			if !o.Start.After(s.Start) && (o.End.IsZero() || o.End.After(s.Start)) {
				n++
			}
		}
		most = max(most, n)
	}
	return most
}

// firstScreen sends the reads a window sends together once it has said hello
// (Controller.reload and #watchProject in the web client), for the project
// open, and returns the slowest of them. repos are the folders of the
// project's repositories when it holds several, whose status the Changes view
// reads one by one.
func (c *testClient) firstScreen(t *testing.T, open proto.Project, repos []string) string {
	t.Helper()
	type read struct {
		method string
		params any
	}
	reads := []read{
		{"projects.list", proto.Empty{}}, {"sessions.list", proto.Empty{}}, {"usage.get", proto.Empty{}},
		{"settings.get", proto.Empty{}}, {"templates.list", proto.Empty{}}, {"requests.list", proto.Empty{}},
		{"term.list", map[string]string{"projectId": ""}},
	}
	if open.ID != "" {
		p := map[string]string{"projectId": open.ID}
		at := map[string]string{"projectId": open.ID, "checkout": ""}
		reads = append(reads,
			read{"vcs.repos", p}, read{"vcs.worktrees.list", p}, read{"term.list", p}, read{"runs.list", p},
			read{"debug.breakpoints", p}, read{"debug.status", p}, read{"tests.status", p},
			read{"lsp.status", at}, read{"files.watch", at}, read{"vcs.status", at},
			read{"files.tree", map[string]string{"projectId": open.ID, "checkout": "", "path": ""}},
		)
		for _, r := range repos {
			reads = append(reads, read{"vcs.status", map[string]string{"projectId": open.ID, "checkout": r}})
		}
	}
	took := make([]time.Duration, len(reads))
	var wg sync.WaitGroup
	for i, r := range reads {
		wg.Add(1)
		go func() {
			defer wg.Done()
			start := time.Now()
			// A folder of repositories is no repository itself, which the
			// window expects.
			if _, err := c.send(r.method, r.params, ""); err != nil && !strings.Contains(err.Error(), "not a git repository") {
				t.Errorf("%v", err)
			}
			took[i] = time.Since(start)
		}()
	}
	wg.Wait()
	order := make([]int, len(reads))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(a, b int) bool { return took[order[a]] > took[order[b]] })
	var out []string
	for _, i := range order[:min(4, len(order))] {
		out = append(out, fmt.Sprintf("%s %v", reads[i].method, took[i].Round(time.Millisecond)))
	}
	return strings.Join(out, ", ")
}

// startupState is what the state directory holds as the host starts.
type startupState struct {
	projects, sessions, history int
	multi                       int  // how many of the projects are folders of several repositories
	uploads                     bool // each checkout holds an upload a month old
	files                       int  // files in each repository; 0 is filesPerRepo
}

// reposPerFolder and filesPerRepo shape each project's checkouts, unless
// startupState says how many files.
const reposPerFolder, filesPerRepo = 4, 300

// seed fills a new state directory, which serve then uses, and returns the
// project a window would open, the first one, with its repositories' folders
// if it holds several.
func (c startupState) seed(t *testing.T) (proto.Project, []string) {
	freshState(t)
	dir, err := state.Dir()
	if err != nil {
		t.Fatal(err)
	}
	projects, err := files.OpenProjects(dir)
	if err != nil {
		t.Fatal(err)
	}
	month := time.Now().Add(-31 * 24 * time.Hour)
	var opened []proto.Project
	var first []string
	for i := range c.projects {
		root := filepath.Join(t.TempDir(), fmt.Sprintf("p%02d", i))
		repos := []string{root}
		if i < c.multi {
			repos = nil
			for r := range reposPerFolder {
				repos = append(repos, filepath.Join(root, fmt.Sprintf("repo%d", r)))
			}
		}
		files := c.files
		if files == 0 {
			files = filesPerRepo
		}
		for _, repo := range repos {
			seedRepo(t, repo, files)
		}
		if i == 0 && c.multi > 0 {
			first = repos
		}
		if c.uploads {
			up := filepath.Join(root, ".flockdeck", "attachments", "0123456789abcdef")
			mustWrite(t, filepath.Join(up, "image-a.png"), "x")
			for _, p := range []string{filepath.Join(up, "image-a.png"), up} {
				if err := os.Chtimes(p, month, month); err != nil {
					t.Fatal(err)
				}
			}
		}
		p, err := projects.Open(root)
		if err != nil {
			t.Fatal(err)
		}
		opened = append(opened, p)
	}
	var saved []proto.Session
	for i := range c.sessions {
		p := opened[i%len(opened)]
		saved = append(saved, proto.Session{ID: fmt.Sprintf("s%02d", i), Name: fmt.Sprintf("Session %d", i), ProjectID: p.ID, Checkout: p.Root, FilesTouched: []string{}})
	}
	if saved != nil {
		data, err := json.Marshal(saved)
		if err != nil {
			t.Fatal(err)
		}
		mustWrite(t, filepath.Join(dir, "sessions.json"), string(data))
	}
	if c.history > 0 {
		var log strings.Builder
		for i := range c.history {
			at := time.Now().Add(-time.Duration(c.history-i) * time.Minute).UTC().Format(time.RFC3339Nano)
			fmt.Fprintf(&log, `{"op":"add","id":"%d","dir":"C:/work/p%02d","path":"src/file%04d.ts","at":"%s","by":{"kind":"you"},"hash":"%064x","size":2000}`+"\n", i, i%10, i%3000, at, i)
		}
		mustWrite(t, filepath.Join(dir, "history", "log.jsonl"), log.String())
	}
	if len(opened) == 0 {
		return proto.Project{}, nil
	}
	return opened[0], first
}

// seedRepo makes a repository of files committed files, a few of them
// changed since. The committed repository is made once for each number of
// files and copied (see gitxtest.Template): a seed of ten takes thirty runs
// of git otherwise.
func seedRepo(t *testing.T, root string, files int) {
	t.Helper()
	seeds.Lock()
	tp, ok := seeds.made[files]
	if !ok {
		tp = gitxtest.NewTemplate(func(t testing.TB, root string) { makeSeedRepo(t, root, files) })
		seeds.made[files] = tp
	}
	seeds.Unlock()
	if err := os.MkdirAll(filepath.Dir(root), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tp.Copy(t), root); err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		mustWrite(t, filepath.Join(root, "src", fmt.Sprintf("d%02d", i), fmt.Sprintf("file%03d.ts", i)), "changed\n")
	}
}

// seeds are seedRepo's templates by number of files. TestMain removes them.
var seeds = struct {
	sync.Mutex
	made map[int]*gitxtest.Template
}{made: map[int]*gitxtest.Template{}}

func removeSeeds() {
	for _, tp := range seeds.made {
		tp.Remove()
	}
}

// makeSeedRepo commits files files in root.
func makeSeedRepo(t testing.TB, root string, files int) {
	t.Helper()
	for i := range files {
		path := filepath.Join(root, "src", fmt.Sprintf("d%02d", i%20), fmt.Sprintf("file%03d.ts", i))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(fmt.Sprintf("export const n%d = %d;\n", i, i)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-q", "-m", "seed")
}

func mustWrite(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}
