package hostlog

import (
	"os"
	"strings"
	"testing"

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
