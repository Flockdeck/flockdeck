package term

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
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
	r := attach(tm)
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
	if _, err := tm.Resize(100, 40, "w", nil); err != nil {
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
	r := attach(tm)
	if changed, err := tm.Resize(120, 33, "phone", nil); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if info := tm.Info(); info.Cols != 120 || info.Rows != 33 || info.ID == "" || info.Title == "" || info.SizedBy != "phone" {
		t.Errorf("info %+v", info)
	}
	// Another window that types takes the size over at the same size: the
	// others are told, and nothing is told twice.
	if changed, _ := tm.Resize(120, 33, "desk", nil); !changed || tm.Info().SizedBy != "desk" {
		t.Errorf("the same size from another window: changed %v, info %+v", changed, tm.Info())
	}
	if changed, _ := tm.Resize(120, 33, "desk", nil); changed {
		t.Error("the same size from the same window was a change")
	}
	if _, err := tm.Resize(0, 5, "desk", nil); err == nil {
		t.Error("a width of 0 was accepted")
	}
	// What a window calls itself goes to every window, so it is short and plain.
	for _, by := range []string{strings.Repeat("a", 65), "desk\u202e", "a b", "<b>"} {
		if _, err := tm.Resize(120, 33, by, nil); err == nil {
			t.Errorf("a window called %q was accepted", by)
		}
	}
	if tm.Info().SizedBy != "desk" {
		t.Errorf("a refused name was kept: %+v", tm.Info())
	}
	// Two windows at once: each is told before the other can change it, so
	// the last size told is the terminal's.
	var told []string
	inPhone, release := make(chan struct{}), make(chan struct{})
	go tm.Resize(90, 30, "phone", func(info proto.Terminal) {
		told = append(told, info.SizedBy)
		close(inPhone)
		<-release
	})
	<-inPhone
	deskDone := make(chan struct{})
	go func() {
		defer close(deskDone)
		tm.Resize(100, 30, "desk", func(info proto.Terminal) { told = append(told, info.SizedBy) })
	}()
	select {
	case <-deskDone:
		t.Error("a second window resized while the first was being told")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	<-deskDone
	if !slices.Equal(told, []string{"phone", "desk"}) || tm.Info().SizedBy != "desk" {
		t.Errorf("told %v, info %+v", told, tm.Info())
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
	match := readUntil(t, attach(tm), regexp.MustCompile(`CHILD=(\d+)=`))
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
	o := &output{replay: newRing(proto.TermReplaySize), readers: map[*Reader]struct{}{}}
	var all []byte
	for i := range 100 {
		chunk := bytes.Repeat([]byte{byte(i)}, 7001)
		all = append(all, chunk...)
		o.publish(chunk)
	}
	r, _, _ := o.attach(nil, false)
	got, err := r.Next(context.Background())
	if err != nil || !bytes.Equal(got, all[len(all)-proto.TermReplaySize:]) {
		t.Fatalf("replay of %d bytes is not the last %d written: %v", len(got), proto.TermReplaySize, err)
	}
	big := bytes.Repeat([]byte("ab"), proto.TermReplaySize)
	o.publish(big)
	if got := o.replay.bytes(); !bytes.Equal(got, big[len(big)-proto.TermReplaySize:]) {
		t.Error("a chunk larger than the buffer is not cut to its end")
	}
}

// The replay buffer takes room as output comes, and holds the last
// TermReplaySize bytes however it was written.
func TestReplayGrowsWithWhatIsWritten(t *testing.T) {
	r := newRing(proto.TermReplaySize)
	var all []byte
	rnd := rand.New(rand.NewPCG(1, 2))
	for i := 0; len(all) < 3*proto.TermReplaySize; i++ {
		p := bytes.Repeat([]byte{byte(i)}, rnd.IntN(40<<10))
		all = append(all, p...)
		r.write(p)
		want := all[max(0, len(all)-proto.TermReplaySize):]
		if got := r.bytes(); !bytes.Equal(got, want) || r.len() != len(want) {
			t.Fatalf("after %d bytes: holds %d, len %d, want the last %d", len(all), len(got), r.len(), len(want))
		}
		if len(all) < proto.TermReplaySize/2 && cap(r.buf) > max(2*len(all), ringStart) {
			t.Fatalf("after %d bytes the buffer takes %d", len(all), cap(r.buf))
		}
	}
}

func TestSlowReaderIsDroppedNotStalled(t *testing.T) {
	o := &output{replay: newRing(16), readers: map[*Reader]struct{}{}}
	slow, _, _ := o.attach(nil, false)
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

// A busy terminal's output is given at most once a frame interval, and the
// first after a quiet spell at once.
func TestBusyOutputIsGivenTogether(t *testing.T) {
	o := &output{replay: newRing(1 << 10), readers: map[*Reader]struct{}{}}
	r, _, _ := o.attach(nil, false)
	ctx := context.Background()
	go func() {
		for range 100 {
			o.publish([]byte("line\r\n"))
			time.Sleep(time.Millisecond)
		}
		o.end()
	}()
	pieces, got := 0, 0
	start := time.Now()
	for {
		p, err := r.NextPaced(ctx)
		if err != nil {
			break
		}
		pieces++
		got += len(p)
	}
	if got != 600 {
		t.Fatalf("got %d bytes, want 600", got)
	}
	if most := int(time.Since(start)/outputEvery) + 2; pieces > most {
		t.Errorf("100 lines came in %d pieces, want at most %d", pieces, most)
	}

	o = &output{replay: newRing(1 << 10), readers: map[*Reader]struct{}{}}
	r, _, _ = o.attach(nil, false)
	o.publish([]byte("$ "))
	r.NextPaced(ctx)
	// Timed by the clock it is given, not by how long this machine takes.
	gave := r.paced
	if w := r.pause(gave.Add(outputEvery / 2)); w <= 0 {
		t.Errorf("half a frame after output, NextPaced waits %v", w)
	}
	if w := r.pause(gave.Add(2 * outputEvery)); w > 0 {
		t.Errorf("an echo after a quiet spell waits %v", w)
	}
	o.publish([]byte("x"))
	if p, _ := r.NextPaced(ctx); string(p) != "x" {
		t.Errorf("after the quiet spell: %q", p)
	}
}

// A remote viewer far behind is given the latest output from a line start,
// after a reset, and stays attached for what follows.
func TestAReaderThatSkipsAheadGetsTheLatestOutput(t *testing.T) {
	o := &output{replay: newRing(proto.TermReplaySize), readers: map[*Reader]struct{}{}}
	r, _, _ := o.attach(nil, true)
	for i := range skipBehind / 10 * 2 {
		o.publish(fmt.Appendf(nil, "%07d\r\n", i))
	}
	p, err := r.Next(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	last := fmt.Sprintf("%07d\r\n", skipBehind/10*2-1)
	if !bytes.HasPrefix(p, []byte(skipped)) || !bytes.HasSuffix(p, []byte(last)) || len(p) > skipBehind {
		t.Fatalf("got %d bytes, %.40q...%q", len(p), p, p[max(0, len(p)-20):])
	}
	if line := p[len(skipped):]; len(line)%9 != 0 {
		t.Errorf("the latest output starts mid-line: %.20q", line)
	}
	o.publish([]byte("next\r\n"))
	if p, _ := r.Next(context.Background()); string(p) != "next\r\n" {
		t.Errorf("then %q, want what followed", p)
	}
}

// A remote viewer starts with the last 64 KiB from a line start, saying
// earlier output was left out, and with all of a short replay.
func TestARemoteReaderStartsWithTheLatestReplay(t *testing.T) {
	o := &output{replay: newRing(proto.TermReplaySize), readers: map[*Reader]struct{}{}}
	o.publish([]byte("$ make\r\n"))
	if _, n, _ := o.attach(nil, true); n != len("$ make\r\n") {
		t.Errorf("a short replay gave %d bytes", n)
	}
	for i := range remoteReplay / 9 * 2 {
		o.publish(fmt.Appendf(nil, "%07d\r\n", i))
	}
	r, n, _ := o.attach(nil, true)
	p, _ := r.Next(context.Background())
	if n != len(p) || n > len(notLoaded)+remoteReplay || !bytes.HasPrefix(p, []byte(notLoaded)) || (n-len(notLoaded))%9 != 0 {
		t.Fatalf("started with %d bytes (said %d): %.60q", len(p), n, p)
	}
	if last := fmt.Sprintf("%07d\r\n", remoteReplay/9*2-1); !bytes.HasSuffix(p, []byte(last)) {
		t.Errorf("the replay ends %q, want the latest line", p[len(p)-9:])
	}
}

func TestTerminalsAreMarkedAndListed(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	tm := startT(t, m, sh("echo mark=%"+Marker+"%", "echo mark=$"+Marker))
	r := attach(tm)
	defer r.Close()
	readUntil(t, r, regexp.MustCompile(`mark=1`))
	if pids := m.PIDs(); len(pids) != 1 || pids[0] != tm.PID() {
		t.Error(pids)
	}
}

// A replay buffer that has wrapped starts after the first line break in its
// oldest bytes, so that it does not open in the middle of an escape sequence,
// and the length given with it is what the reader is sent.
func TestReplayStartsAtALine(t *testing.T) {
	o := &output{replay: newRing(32), readers: map[*Reader]struct{}{}}
	o.publish([]byte("[0;32mhalf\nline two\nline three!!"))
	r, n, err := o.attach(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := r.Next(context.Background())
	if string(got) != "line two\nline three!!" || n != len(got) {
		t.Fatalf("%q, length %d", got, n)
	}
	// Not wrapped: all of it.
	o = &output{replay: newRing(64), readers: map[*Reader]struct{}{}}
	o.publish([]byte("abc\ndef"))
	if _, n, _ := o.attach(nil, false); n != 7 {
		t.Fatal(n)
	}
	// No line break near the start: all of it.
	o = &output{replay: newRing(8), readers: map[*Reader]struct{}{}}
	o.publish([]byte("0123456789"))
	if _, n, _ := o.attach(nil, false); n != 8 {
		t.Fatal(n)
	}
}

type budget struct {
	mu        sync.Mutex
	held, max int64
}

func (b *budget) reserve(n int64) (func(), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.held+n > b.max {
		return nil, errors.New("too much is waiting")
	}
	b.held += n
	return sync.OnceFunc(func() { b.mu.Lock(); b.held -= n; b.mu.Unlock() }), nil
}

func (b *budget) now() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held
}

// What a reader holds is counted as it grows and given back as it is read, so
// a reader that keeps up costs little; one that falls behind its budget is
// dropped.
func TestReaderBudgetGrowsWithTheBacklog(t *testing.T) {
	b := &budget{max: 1 << 20}
	o := &output{replay: newRing(64), readers: map[*Reader]struct{}{}}
	o.publish([]byte("earlier"))
	r, _, err := o.attach(b.reserve, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := b.now(); got != budgetStep {
		t.Fatalf("held %d at attach", got)
	}
	ctx := context.Background()
	if _, err := r.Next(ctx); err != nil {
		t.Fatal(err)
	}
	o.publish(make([]byte, 100))
	if _, err := r.Next(ctx); err != nil {
		t.Fatal(err)
	}
	// The first chunk has been given back; the second is held until the next
	// call.
	if got := b.now(); got != budgetStep {
		t.Fatalf("held %d while one chunk is out", got)
	}
	for range 5 {
		o.publish(make([]byte, 200<<10))
	}
	if _, err := r.Next(ctx); !errors.Is(err, ErrLagged) {
		t.Fatalf("over budget: %v", err)
	}
	r.Close()
	if got := b.now(); got != 0 {
		t.Fatalf("held %d after Close", got)
	}
	if _, _, err := o.attach(func(int64) (func(), error) { return nil, errors.New("full") }, false); err == nil {
		t.Fatal("attached with no room")
	}
}

// A reader that follows starts with what is written next, and holds nothing
// of the replay: the screen watchers of every session share one budget, and a
// full terminal's replay is 512 KiB.
func TestAFollowingReaderStartsWithWhatComesNext(t *testing.T) {
	b := &budget{max: 1 << 20}
	o := &output{replay: newRing(proto.TermReplaySize), readers: map[*Reader]struct{}{}}
	o.publish(bytes.Repeat([]byte("earlier\r\n"), proto.TermReplaySize/9))
	r := o.follow(b.reserve)
	if got := b.now(); got != 0 {
		t.Fatalf("held %d before anything followed", got)
	}
	o.publish([]byte("next"))
	if p, err := r.Next(context.Background()); err != nil || string(p) != "next" {
		t.Fatalf("read %.20q, %v", p, err)
	}
}

// attach reads tm's output with no budget.
func attach(tm *Term) *Reader {
	r, _, _ := tm.AttachBudget(nil, false)
	return r
}
