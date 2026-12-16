package hostlog

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/redact/redacttest"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

// The log file holds none of the known secrets a host may come to print.
func TestTheLogHoldsNoTokensOrKeys(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	logger := log.New(l, "flockdeck: ", log.LstdFlags)
	for _, s := range redacttest.Secrets {
		logger.Print(s.Line)
	}
	got, err := l.All()
	if err != nil {
		t.Fatal(err)
	}
	redacttest.Leaked(t, string(got))
}

func TestRotationKeepsFiveFiles(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.max = 10
	for _, s := range []string{"one", "two", "three", "four", "five", "six", "seven"} {
		l.Write([]byte(s + " 123456\n"))
	}
	all, err := l.All()
	if err != nil {
		t.Fatal(err)
	}
	want := "three 123456\nfour 123456\nfive 123456\nsix 123456\nseven 123456\n"
	if string(all) != want {
		t.Errorf("kept %q", all)
	}
	tail, err := l.Tail(3)
	if err != nil || len(tail) != 1 || tail[0] != "seven 123456" {
		t.Errorf("tail %q %v", tail, err)
	}
}

// A rotation whose new file cannot be opened must not end the log for good.
func TestTheLogComesBackAfterAFailedRotation(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.max = 10
	l.Write([]byte("first 123456\n"))
	// The folder the log goes to is gone, so the rotation cannot open a file.
	l.path = filepath.Join(dir, "gone", "host.log")
	l.Write([]byte("lost 123456\n"))
	if l.f != nil {
		t.Fatal("a file was opened in a folder that is not there")
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		t.Fatal(err)
	}
	l.Write([]byte("back 123456\n"))
	if b, err := os.ReadFile(l.path); err != nil || string(b) != "back 123456\n" {
		t.Fatalf("after the folder came back: %q %v", b, err)
	}
	l.Close()
	l.Write([]byte("closed 123456\n"))
	if l.f != nil {
		t.Fatal("a closed log opened its file again")
	}
}

// A code= value with a letter, a % or six or more characters is hidden; a
// short number, as an exit or status code, is kept.
// A log file another program held could not be moved aside, but the older
// files were moved up on every write after, so the history was pushed out
// while the file stayed where it was.
func TestAFileThatCannotBeMovedKeepsTheOlderLogs(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	clock := time.Now()
	l.now = func() time.Time { return clock }
	l.max = 10
	l.Write([]byte("one 123456\n"))
	l.Write([]byte("two 123456\n")) // host.log.1 is "one"
	held := true
	tries := 0
	defer func() { rename = os.Rename }()
	rename = func(from, to string) error {
		if from == l.path {
			tries++
			if held {
				return &os.LinkError{Op: "rename", Old: from, New: to, Err: errors.New("held by another program")}
			}
		}
		return os.Rename(from, to)
	}
	for _, s := range []string{"three", "four", "five", "six", "seven"} {
		l.Write([]byte(s + " 123456\n"))
	}
	if tries != 1 {
		t.Errorf("tried to move the held file %d times within a minute", tries)
	}
	all, err := l.All()
	if err != nil {
		t.Fatal(err)
	}
	want := "one 123456\ntwo 123456\nthree 123456\nfour 123456\nfive 123456\nsix 123456\nseven 123456\n"
	if string(all) != want {
		t.Fatalf("kept %q", all)
	}
	// Let go, and a minute on, the next write rotates.
	held = false
	clock = clock.Add(retryRotation)
	l.Write([]byte("eight 123456\n"))
	if b, err := os.ReadFile(l.path); err != nil || string(b) != "eight 123456\n" {
		t.Fatalf("after the file was let go: %q %v", b, err)
	}
	if b, err := os.ReadFile(l.old(1)); err != nil || !strings.HasPrefix(string(b), "two 123456\nthree") {
		t.Fatalf("host.log.1 is %q %v", b, err)
	}
	if b, err := os.ReadFile(l.old(2)); err != nil || string(b) != "one 123456\n" {
		t.Fatalf("host.log.2 is %q %v", b, err)
	}
}

// A line the disk had room for only part of is cut there, and the next line
// starts on a line of its own instead of finishing it; the host goes on.
func TestALineCutShortByAFullDiskDoesNotSwallowTheNext(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	defer func() { write = (*os.File).Write }()
	room := 0 // bytes the disk takes before it is full; -1 for no limit
	write = func(f *os.File, b []byte) (int, error) {
		if room < 0 || len(b) <= room {
			return f.Write(b)
		}
		n, _ := f.Write(b[:room])
		room = 0
		return n, errors.New("no space left on device")
	}
	room = 8
	if n, err := l.Write([]byte("first line\n")); n != len("first line\n") || err != nil {
		t.Fatalf("the write failed its caller: %d, %v", n, err)
	}
	l.Write([]byte("lost line\n")) // no room at all
	room = -1
	l.Write([]byte("second line\n"))
	got, err := l.All()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "first li\nsecond line\n" {
		t.Errorf("the log holds %q", got)
	}
}

// A stderr that refuses a line keeps it from neither the log file nor the
// lines after it.
func TestAFailingStderrDoesNotKeepLinesFromTheLog(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	logger := log.New(l.Beside(refusing{}), "", 0)
	logger.Print("one")
	logger.Print("two")
	if got, _ := l.All(); string(got) != "one\ntwo\n" {
		t.Errorf("the log holds %q", got)
	}
}

type refusing struct{}

func (refusing) Write([]byte) (int, error) { return 0, errors.New("no space left on device") }
