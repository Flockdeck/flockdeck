package debug

import (
	"context"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// delveTerminals starts the typed dlv command as a process of its own, in
// place of a shell; the adapter is then its own root.
type delveTerminals struct {
	t     *testing.T
	procs []*exec.Cmd
}

func (d *delveTerminals) Launch(_, dir, title, command string, _ []string, _, _ int) (proto.Terminal, int, error) {
	words := strings.Fields(command)
	for i, w := range words {
		words[i] = strings.Trim(w, "'")
	}
	cmd := exec.Command(words[0], words[1:]...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		return proto.Terminal{}, 0, err
	}
	d.procs = append(d.procs, cmd)
	return proto.Terminal{ID: "t1", Title: title}, cmd.Process.Pid, nil
}

func (d *delveTerminals) Close(string, string)      {}
func (d *delveTerminals) EndCommand(string, string) {}

func (d *delveTerminals) Print(_, _, text string) { os.Stderr.WriteString(text) }

const delveProgram = `package main

import "fmt"

func double(x int) int {
	return x * 2
}

func main() {
	n := 3
	items := []int{1, 2, 3}
	m := double(n)
	fmt.Println(n, m, len(items))
}
`

// The whole path against the real Delve: it runs once dlv is on the PATH.
func TestWithDelve(t *testing.T) {
	if _, err := exec.LookPath("dlv"); err != nil {
		t.Skip("dlv is not on the PATH")
	}
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module example.com/p\n\ngo 1.22\n", "main.go": delveProgram} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bps, _ := OpenBreakpoints(BreakpointFile(filepath.Join(t.TempDir(), "breakpoints.json")))
	states := make(chan proto.DebugState, 64)
	terms := &delveTerminals{t: t}
	var g *Debugger
	g = New(Deps{
		Runs:        fakeRuns{"r1": {ID: "r1", Name: "p", Command: "go run ."}},
		Breakpoints: bps,
		Resolve:     func(proto.CheckoutParams) (string, error) { return dir, nil },
		Folder:      func(dir, p string) (string, error) { return filepath.Join(dir, p), nil },
		Terminals:   terms,
		Record:      func(context.Context, string, string) {},
		Broadcast: func(_ string, data any) {
			if e, ok := data.(proto.DebugState); ok {
				states <- g.Status(e.ProjectID)
			}
		},
		Log: log.New(io.Discard, "", 0),
	})
	t.Cleanup(func() {
		g.Close()
		for _, p := range terms.procs {
			_ = p.Process.Kill()
			_ = p.Wait()
		}
	})
	until := func(state string) proto.DebugState {
		t.Helper()
		for {
			select {
			case s := <-states:
				if s.State == state {
					return s
				}
				if s.State == proto.DebugEnded {
					t.Fatalf("ended waiting for %s: %+v", state, s)
				}
			case <-time.After(2 * time.Minute):
				t.Fatalf("no %s", state)
			}
		}
	}
	ctx := context.Background()
	if _, err := g.SetBreakpoints(ctx, proto.DebugSetBreakpointsParams{ProjectID: "p", Path: "main.go", Breakpoints: []proto.DebugBreakpoint{{Line: 12, Condition: "n == 3"}}}); err != nil {
		t.Fatal(err)
	}
	started, err := g.Start(ctx, proto.DebugStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, ID: "r1", Command: "go run ."})
	if err != nil {
		t.Fatal(err)
	}
	stop := until(proto.DebugStopped)
	if stop.Path != "main.go" || stop.Line != 12 {
		t.Fatalf("stopped at %+v", stop)
	}
	s, err := g.session(started.Session)
	if err != nil {
		t.Fatal(err)
	}
	stack, err := s.stack(ctx, stop.Thread)
	if err != nil || len(stack.Frames) == 0 || stack.Frames[0].Name != "main.main" {
		t.Fatalf("stack %+v, %v", stack, err)
	}
	scopes, err := s.scopes(ctx, stack.Frames[0].ID)
	if err != nil || len(scopes.Scopes) == 0 {
		t.Fatalf("scopes %+v, %v", scopes, err)
	}
	locals, err := s.variables(ctx, proto.DebugVariablesParams{Ref: scopes.Scopes[0].Ref})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]proto.DebugVariable{}
	for _, v := range locals.Variables {
		found[v.Name] = v
	}
	if found["n"].Value != "3" || found["items"].Indexed != 3 {
		t.Fatalf("locals %+v", locals.Variables)
	}
	elems, err := s.variables(ctx, proto.DebugVariablesParams{Ref: found["items"].Ref, Start: 1, Count: 2})
	if err != nil || len(elems.Variables) != 2 || elems.Variables[0].Value != "2" {
		t.Fatalf("items[1:3] %+v, %v", elems.Variables, err)
	}
	if err := s.step(ctx, "stepIn", stop.Thread); err != nil {
		t.Fatal(err)
	}
	if in := until(proto.DebugStopped); in.Line != 6 {
		t.Fatalf("stepped into %+v", in)
	}
	if err := s.step(ctx, "stepOut", stop.Thread); err != nil {
		t.Fatal(err)
	}
	until(proto.DebugStopped)
	if err := s.step(ctx, "next", stop.Thread); err != nil {
		t.Fatal(err)
	}
	if next := until(proto.DebugStopped); next.Line != 13 {
		t.Fatalf("stepped over to %+v", next)
	}
	if err := s.step(ctx, "continue", stop.Thread); err != nil {
		t.Fatal(err)
	}
	end := until(proto.DebugEnded)
	if end.Error != "" || end.ExitCode == nil || *end.ExitCode != 0 {
		t.Fatalf("ended %+v", end)
	}
}
