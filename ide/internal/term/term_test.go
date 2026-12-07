package term

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func sh(windows, unix string) []string {
	if runtime.GOOS == "windows" {
		return []string{"cmd.exe", "/d", "/c", windows}
	}
	return []string{"/bin/sh", "-c", unix}
}

func startT(t *testing.T, m *Manager, argv []string) *Term {
	t.Helper()
	tm, err := m.Start(Spec{Dir: t.TempDir(), Argv: argv, Env: os.Environ()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tm.Close() })
	return tm
}

// readUntil reads until the output matches re, or ends.
func readUntil(t *testing.T, r *Reader, re *regexp.Regexp) [][]byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var all []byte
	for {
		p, err := r.Next(ctx)
		all = append(all, p...)
		if m := re.FindSubmatch(all); m != nil {
			return m
		}
		if err != nil {
			t.Fatalf("%v waiting for %s in %q", err, re, all)
		}
	}
}

func waitDone(t *testing.T, tm *Term) {
	t.Helper()
	select {
	case <-tm.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("the terminal did not end")
	}
}

func TestOutputExitAndReplayAfterExit(t *testing.T) {
	m := NewManager()
	tm := startT(t, m, sh("echo hello-term& exit 3", "echo hello-term; exit 3"))
	waitDone(t, tm)
	if got := tm.ExitCode(); got != 3 {
		t.Errorf("exit code %d, want 3", got)
	}
	r := tm.Attach()
	readUntil(t, r, regexp.MustCompile("hello-term"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		if _, err := r.Next(ctx); err != nil {
			if !errors.Is(err, io.EOF) {
				t.Fatalf("after the replay: %v, want EOF", err)
			}
			break
		}
	}
	var pe *proto.Error
	if _, err := tm.Write([]byte("x")); !errors.As(err, &pe) || pe.Code != proto.CodeNotFound {
		t.Errorf("write after exit: %v", err)
	}
	if err := tm.Resize(100, 40); err != nil {
		t.Errorf("resize after exit: %v", err)
	}
}

func TestInputAndResize(t *testing.T) {
	m := NewManager()
	argv := []string{"/bin/sh"}
	if runtime.GOOS == "windows" {
		argv = []string{"cmd.exe", "/d"}
	}
	tm := startT(t, m, argv)
	r := tm.Attach()
	if err := tm.Resize(120, 33); err != nil {
		t.Fatal(err)
	}
	if info := tm.Info(); info.Cols != 120 || info.Rows != 33 || info.ID == "" || info.Title == "" {
		t.Errorf("info %+v", info)
	}
	if err := tm.Resize(0, 5); err == nil {
		t.Error("a width of 0 was accepted")
	}
	// The arithmetic makes the answer differ from the echo of what was typed.
	line := "echo got-$((6*7))\r"
	if runtime.GOOS == "windows" {
		line = "set /a 6*7*1000\r"
	}
	if err := tm.Input([]byte(line)); err != nil {
		t.Fatal(err)
	}
	readUntil(t, r, regexp.MustCompile("got-42|42000"))
}

// No child survives Close.
func TestCloseKillsTheProcessTree(t *testing.T) {
	m := NewManager()
	tm := startT(t, m, childArgv())
	match := readUntil(t, tm.Attach(), regexp.MustCompile(`CHILD=(\d+)=`))
	child, _ := strconv.Atoi(string(match[1]))
	if !alive(child) {
		t.Fatalf("child %d is not running", child)
	}
	parent := tm.PID()
	if err := tm.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for alive(child) || alive(parent) {
		if time.Now().After(deadline) {
			t.Fatalf("still running after Close: child %v, parent %v", alive(child), alive(parent))
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := m.Get(tm.ID()); err == nil {
		t.Error("the closed terminal is still held")
	}
	waitDone(t, tm)
}

func TestCloseAllRefusesNewTerminals(t *testing.T) {
	m := NewManager()
	tm := startT(t, m, sh("ping -n 30 127.0.0.1", "sleep 30"))
	m.CloseAll()
	waitDone(t, tm)
	if _, err := m.Start(Spec{Dir: t.TempDir(), Argv: sh("exit 0", "exit 0")}); err == nil {
		t.Error("started a terminal after CloseAll")
	}
}

func TestStartErrors(t *testing.T) {
	m := NewManager()
	for _, spec := range []Spec{{}, {Dir: t.TempDir() + "/gone"}, {Dir: t.TempDir(), Argv: []string{"no-such-program-here"}}} {
		var pe *proto.Error
		if _, err := m.Start(spec); !errors.As(err, &pe) {
			t.Errorf("%+v: %v, want a proto error", spec, err)
		}
	}
}

func TestReplayIsBounded(t *testing.T) {
	o := &output{replay: ring{buf: make([]byte, proto.TermReplaySize)}, readers: map[*Reader]struct{}{}}
	var all []byte
	for i := range 100 {
		chunk := bytes.Repeat([]byte{byte(i)}, 7001)
		all = append(all, chunk...)
		o.publish(chunk)
	}
	got, err := o.attach().Next(context.Background())
	if err != nil || !bytes.Equal(got, all[len(all)-proto.TermReplaySize:]) {
		t.Fatalf("replay of %d bytes is not the last %d written: %v", len(got), proto.TermReplaySize, err)
	}
	big := bytes.Repeat([]byte("ab"), proto.TermReplaySize)
	o.publish(big)
	if got := o.replay.bytes(); !bytes.Equal(got, big[len(big)-proto.TermReplaySize:]) {
		t.Error("a chunk larger than the buffer is not cut to its end")
	}
}

func TestSlowReaderIsDroppedNotStalled(t *testing.T) {
	o := &output{replay: ring{buf: make([]byte, 16)}, readers: map[*Reader]struct{}{}}
	slow := o.attach()
	for range maxBacklog/1024 + 2 {
		o.publish(make([]byte, 1024))
	}
	if _, err := slow.Next(context.Background()); !errors.Is(err, ErrLagged) {
		t.Fatalf("slow reader: %v, want ErrLagged", err)
	}
	if len(o.readers) != 0 {
		t.Error("the dropped reader is still fed")
	}
}

func TestTerminalsAreMarkedAndListed(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	tm := startT(t, m, sh("echo mark=%"+Marker+"%", "echo mark=$"+Marker))
	r := tm.Attach()
	defer r.Close()
	readUntil(t, r, regexp.MustCompile(`mark=1`))
	if pids := m.PIDs(); len(pids) != 1 || pids[0] != tm.PID() {
		t.Error(pids)
	}
}
