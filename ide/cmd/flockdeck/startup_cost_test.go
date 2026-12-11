package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/proto"
)

// TestStartupCost measures how long serve takes to answer a hello and list
// the sessions, with a state directory of 0, 10 or 50 projects, 0 or 30 saved
// sessions, a long local history and checkouts holding uploads old enough to
// sweep. It is a measurement, not a check, so it runs only when STARTUP_COST
// is set.
func TestStartupCost(t *testing.T) {
	if os.Getenv("STARTUP_COST") == "" {
		t.Skip("set STARTUP_COST to measure how long the host takes to start")
	}
	cases := []startupState{
		{}, {projects: 10}, {projects: 50},
		{projects: 10, sessions: 30}, {projects: 50, sessions: 30},
		{projects: 50, sessions: 30, history: 50000, uploads: true},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%dp-%ds-%dh-%v", c.projects, c.sessions, c.history, c.uploads), func(t *testing.T) {
			c.seed(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r, w := io.Pipe()
			done := make(chan int, 1)
			start := time.Now()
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
			c2 := dialIdle(t, ctx, page.Host, strings.TrimPrefix(page.Fragment, proto.TokenFragment+"="))
			hello := time.Since(start)
			var list proto.SessionList
			c2.call("sessions.list", proto.Empty{}, &list)
			t.Logf("hello after %v, %d sessions listed after %v", hello.Round(time.Millisecond), len(list.Sessions), time.Since(start).Round(time.Millisecond))
			cancel()
			<-done
		})
	}
}

// startupState is what the state directory holds as the host starts.
type startupState struct {
	projects, sessions, history int
	uploads                     bool // each checkout holds an upload a month old
}

// seed fills a new state directory, which serve then uses.
func (c startupState) seed(t *testing.T) {
	fresh := t.TempDir()
	for _, v := range []string{"APPDATA", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(v, fresh)
	}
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
	for i := range c.projects {
		root := filepath.Join(t.TempDir(), fmt.Sprintf("p%02d", i))
		if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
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
