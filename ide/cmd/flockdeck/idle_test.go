package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"runtime/pprof"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jmwri/flockdeck/ide/internal/claude"
	"github.com/jmwri/flockdeck/ide/proto"
)

// TestIdleCost measures what a host with three open projects, one of 50,000
// files, and four idle sessions costs while nothing happens: first with a
// client attached, then with none. It is a measurement, not a check, so it
// runs only when IDLE_COST_MINUTES gives the minutes of each half. git
// is counted through a shim on PATH, gopls is the lsp tests' fake, and claude
// waits for its input. IDLE_COST_PROFILE names a folder for a CPU profile of
// each half. IDLE_COST_REPOS names a folder to keep the repositories
// in between runs, since making them takes minutes.
func TestIdleCost(t *testing.T) {
	minutes, _ := strconv.ParseFloat(os.Getenv("IDLE_COST_MINUTES"), 64)
	if minutes <= 0 {
		t.Skip("set IDLE_COST_MINUTES to measure the idle cost")
	}
	half := time.Duration(minutes * float64(time.Minute))
	bin := t.TempDir()
	exe := func(name string) string {
		if runtime.GOOS == "windows" {
			return name + ".exe"
		}
		return name
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for src, name := range map[string]string{"./testdata/gitcount": "git", "./testdata/idleclaude": "claude", "../../internal/lsp/testdata/fakels": "gopls"} {
		if out, err := exec.Command("go", "build", "-o", filepath.Join(bin, exe(name)), src).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	gitLog := filepath.Join(bin, "git.log")
	t.Setenv("GITCOUNT_REAL", realGit)
	t.Setenv("GITCOUNT_LOG", gitLog)

	kept := os.Getenv("IDLE_COST_REPOS")
	if kept == "" {
		kept = t.TempDir()
	}
	repos := []string{
		idleRepo(t, realGit, filepath.Join(kept, "big"), 500, 100),
		idleRepo(t, realGit, filepath.Join(kept, "small1"), 10, 20),
		idleRepo(t, realGit, filepath.Join(kept, "small2"), 10, 20),
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, w := io.Pipe()
	done := make(chan int, 1)
	go func() { done <- run(ctx, []string{"serve"}, nil, w, io.Discard) }()
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, r) }()
	page, err := url.Parse(strings.TrimSpace(strings.TrimPrefix(line, "Flockdeck is at ")))
	if err != nil {
		t.Fatal(err)
	}
	token := strings.TrimPrefix(page.Fragment, proto.TokenFragment+"=")
	c := dialIdle(t, ctx, page.Host, token)

	for i, dir := range repos {
		var p proto.Project
		c.call("projects.open", proto.ProjectOpenParams{Path: dir}, &p)
		at := proto.CheckoutParams{ProjectID: p.ID}
		c.call("files.watch", at, nil)
		c.call("files.tree", proto.PathParams{CheckoutParams: at}, nil)
		for f := range 5 {
			c.call("files.tree", proto.PathParams{CheckoutParams: at, Path: fmt.Sprintf("d%03d", f)}, nil)
		}
		c.call("vcs.status", at, nil)
		c.call("vcs.worktrees.list", proto.ProjectParams{ProjectID: p.ID}, nil)
		c.call("lsp.sync", proto.LSPSyncParams{PathParams: proto.PathParams{CheckoutParams: at, Path: "d000/f000.go"}, Text: "package d\n"}, nil)
		for range map[int]int{0: 2, 1: 1, 2: 1}[i] {
			var s proto.Session
			c.call("sessions.start", proto.SessionStartParams{CheckoutParams: at}, &s)
		}
	}
	time.Sleep(30 * time.Second) // starting settles

	measure := func(name string) {
		os.Remove(gitLog)
		if dir := os.Getenv("IDLE_COST_PROFILE"); dir != "" {
			f, err := os.Create(filepath.Join(dir, strings.ReplaceAll(name, " ", "-")+".pprof"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := pprof.StartCPUProfile(f); err != nil {
				t.Fatal(err)
			}
			defer pprof.StopCPUProfile()
		}
		cpu0, wall0 := hostCPU(), time.Now()
		var goMem, treeMem []uint64
		for time.Since(wall0) < half {
			time.Sleep(10 * time.Second)
			goMem = append(goMem, goBytes())
			treeMem = append(treeMem, claude.TreeMemory(os.Getpid()))
		}
		cpu := hostCPU() - cpu0
		runs, gitCPU := gitRuns(t, gitLog)
		var list []string
		for _, k := range slices.Sorted(maps.Keys(runs)) {
			list = append(list, fmt.Sprintf("%s %d", k, runs[k]))
		}
		t.Logf("%s, %s: host CPU %.2f s (%.2f%% of a core), git runs %d (%s) taking %.2f s CPU, Go memory avg %d MB max %d MB, process tree max %d MB",
			name, half, cpu.Seconds(), 100*cpu.Seconds()/half.Seconds(), total(runs), strings.Join(list, ", "), gitCPU.Seconds(),
			avg(goMem)>>20, slices.Max(goMem)>>20, slices.Max(treeMem)>>20)
	}
	measure("a client attached")
	c.close()
	measure("no client attached")
	cancel()
	<-done
}

// idleRepo makes dir a committed repository of folders × files Go files,
// unless it is one already.
func idleRepo(t *testing.T, git, dir string, folders, files int) string {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, ".git", "made")); err == nil {
		return dir
	}
	_ = os.RemoveAll(dir)
	for d := range folders {
		sub := filepath.Join(dir, fmt.Sprintf("d%03d", d))
		if err := os.MkdirAll(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		for f := range files {
			text := fmt.Sprintf("package d%03d\n\nconst F%d = %d\n", d, f, f)
			if err := os.WriteFile(filepath.Join(sub, fmt.Sprintf("f%03d.go", f)), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "files"}} {
		cmd := exec.Command(git, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "made"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func gitRuns(t *testing.T, log string) (map[string]int, time.Duration) {
	runs := map[string]int{}
	var cpu time.Duration
	data, err := os.ReadFile(log)
	if err != nil {
		return runs, 0
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		name, ms, _ := strings.Cut(line, " ")
		n, _ := strconv.Atoi(ms)
		runs[name]++
		cpu += time.Duration(n) * time.Millisecond
	}
	return runs, cpu
}

func total(m map[string]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

func avg(xs []uint64) uint64 {
	var s uint64
	for _, x := range xs {
		s += x
	}
	return s / uint64(max(len(xs), 1))
}

func goBytes() uint64 {
	s := []metrics.Sample{{Name: "/memory/classes/total:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

type idleClient struct {
	t   *testing.T
	ctx context.Context
	ws  *websocket.Conn
	id  uint64
}

func dialIdle(t *testing.T, ctx context.Context, host, token string) *idleClient {
	ws, _, err := websocket.Dial(ctx, "ws://"+host+proto.WSPath, &websocket.DialOptions{
		HTTPHeader:   http.Header{"Origin": {"http://" + host}},
		Subprotocols: []string{proto.Subprotocol, proto.TokenProtocolPrefix + token},
	})
	if err != nil {
		t.Fatal(err)
	}
	ws.SetReadLimit(proto.HeaderSize + proto.MaxControl)
	c := &idleClient{t: t, ctx: ctx, ws: ws}
	c.call("hello", proto.HelloParams{Major: proto.Major}, nil)
	return c
}

// call sends a request and reads until its answer, passing over events and
// stream frames.
func (c *idleClient) call(method string, params, result any) {
	c.t.Helper()
	c.id++
	raw, _ := json.Marshal(params)
	b, _ := json.Marshal(proto.Request{ID: c.id, Method: method, Params: raw})
	f, _ := proto.Frame{Type: proto.FrameControl, Payload: b}.Encode()
	if err := c.ws.Write(c.ctx, websocket.MessageBinary, f); err != nil {
		c.t.Fatal(err)
	}
	for {
		_, b, err := c.ws.Read(c.ctx)
		if err != nil {
			c.t.Fatal(err)
		}
		f, err := proto.Decode(b)
		if err != nil || f.Type != proto.FrameControl {
			continue
		}
		var r proto.Response
		if json.Unmarshal(f.Payload, &r) != nil || r.ID != c.id {
			continue
		}
		if r.Error != nil {
			c.t.Fatalf("%s: %v", method, r.Error)
		}
		if result != nil {
			if err := json.Unmarshal(r.Result, result); err != nil {
				c.t.Fatal(err)
			}
		}
		return
	}
}

func (c *idleClient) close() { c.ws.Close(websocket.StatusNormalClosure, "") }
