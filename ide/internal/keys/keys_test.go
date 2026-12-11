package keys

import (
	"encoding/json"
	"github.com/jmwri/flockdeck/ide/internal/statefile/statefiletest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

const secret = "sk-ant-test-0123456789abcdefghij9fQ2"

func TestKeysAreStoredAndNeverListed(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set("ANTHROPIC_API_KEY", "p1", " "+secret+"\n"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("ANTHROPIC_AUTH_TOKEN", "p2", "short"); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(s.List())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), secret) || strings.Contains(string(out), "short") || !strings.Contains(string(out), "sk-ant-…9fQ2") {
		t.Fatalf("listed %s", out)
	}
	if got := s.Env("p1"); !slices.Equal(got, []string{"ANTHROPIC_API_KEY=" + secret}) {
		t.Fatalf("env %v", got)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(filepath.Join(dir, "keys.json"))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v %v", fi.Mode(), err)
		}
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := again.Remove("ANTHROPIC_API_KEY", "p1"); err != nil {
		t.Fatal(err)
	}
	if len(again.Env("p1")) != 0 || len(again.List().Keys) != 1 {
		t.Fatalf("after remove %+v", again.List())
	}
	if again.Remove("ANTHROPIC_API_KEY", "p1") == nil {
		t.Fatal("removed twice")
	}
}

func TestSetRefuses(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][2]string{{"PATH", "x"}, {"NODE_OPTIONS", "x"}, {"ANTHROPIC_A=B", "x"}, {"ANTHROPIC_API_KEY", ""}, {"ANTHROPIC_API_KEY", "a\nb"}} {
		if s.Set(bad[0], "p", bad[1]) == nil {
			t.Errorf("took %q=%q", bad[0], bad[1])
		}
	}
}

// A damaged keys.json is moved aside, kept, and the host starts with no keys.
func TestADamagedKeysFileIsSetAside(t *testing.T) {
	dir := t.TempDir()
	movedAside := statefiletest.Damage(t, filepath.Join(dir, "keys.json"))
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	movedAside()
}
