package hostlog

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func TestTheLogHoldsNoTokensOrKeys(t *testing.T) {
	secret := []string{
		strings.Repeat("ab12", 16),
		"sk-ant-api03-abcdefgh_1234",
		"hunter2hunter2",
		"Qm9ndXNLZXlNYXRlcmlhbDEyMzQ1Njc4OTBhYmNkZWZH",
		"MC4CAQAwBQYDK2VwBCIEIA",
	}
	in := "token " + secret[0] + "\nkey " + secret[1] + "\npassword=" + secret[2] + "\nblob " + secret[3] +
		"\n-----BEGIN PRIVATE KEY-----\n" + secret[4] + "\n-----END PRIVATE KEY-----\n" +
		"Authorization: Bearer abcdefgh12345\nat http://127.0.0.1:5/#t=abcdefgh12345\n"
	got := Scrub(in)
	for _, s := range append(secret, "abcdefgh12345") {
		if strings.Contains(got, s) {
			t.Errorf("%q was kept in:\n%s", s, got)
		}
	}
	plain := `open C:\Users\someone\a-very-long-folder-name-that-goes-on-and-on-and-on\x.go: access denied`
	if Scrub(plain) != plain {
		t.Errorf("a path was changed: %s", Scrub(plain))
	}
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
func TestAnExitCodeIsKept(t *testing.T) {
	for _, c := range []struct {
		in     string
		hidden bool
	}{
		{"claude exited with exit code: 1", false},
		{"status code=404", false},
		{"code=1", false},
		{"code 3", false},
		{"code=4/0AeanS0abc-def", true},
		{"?code=Zx81kQ92&state=1", true},
		{`"code": "a1b2c3d4e5"`, true},
		{"?code=4%2F0AeaYabc&state=1", true},
		{"code=ab12", true},
		{"code=4%2F", true},
		{"code=123456", true},
	} {
		got := Scrub(c.in)
		if c.hidden && (!strings.Contains(got, "[hidden]") || strings.Contains(got, "2F") || strings.Contains(got, "ab12")) {
			t.Errorf("%q was kept: %q", c.in, got)
		}
		if !c.hidden && got != c.in {
			t.Errorf("%q became %q", c.in, got)
		}
	}
}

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
