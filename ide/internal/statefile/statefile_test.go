package statefile_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/statefile"
)

func TestAFileThatIsNotThereLeavesTheValueAsItIs(t *testing.T) {
	v := []string{"default"}
	found, err := statefile.Load(filepath.Join(t.TempDir(), "roles.json"), &v)
	if found || err != nil || len(v) != 1 || v[0] != "default" {
		t.Errorf("%v %v %v", found, err, v)
	}
}

func TestWhatIsSavedIsLoaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.json")
	if err := statefile.Save(path, map[string]int{"a": 1}); err != nil {
		t.Fatal(err)
	}
	var got map[string]int
	if found, err := statefile.Load(path, &got); !found || err != nil || got["a"] != 1 {
		t.Errorf("%v %v %v", found, err, got)
	}
}

// A damaged file is named and not quoted.
func TestADamagedFileIsNamedAndNotQuoted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.json")
	if err := os.WriteFile(path, []byte(`{"secret-key-material`), 0o600); err != nil {
		t.Fatal(err)
	}
	var v map[string]string
	_, err := statefile.Load(path, &v)
	if !errors.Is(err, statefile.ErrDamaged) || err.Error() != "keys.json is damaged" || strings.Contains(err.Error(), "secret") {
		t.Errorf("%v", err)
	}
}

// A damaged file the host can start without is moved aside, kept as it was,
// and read as not there; a sound or missing one is left alone.
func TestRecoverMovesADamagedFileAside(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "runs.json")
	if err := os.WriteFile(path, []byte(`{"p":[{"id":"a"`), 0o600); err != nil {
		t.Fatal(err)
	}
	v := map[string]any{"left": 1}
	found, aside, err := statefile.Recover(path, &v)
	if err != nil || found || len(v) != 0 || !strings.HasPrefix(filepath.Base(aside), "runs.json.damaged-") {
		t.Fatalf("found %v, aside %q, err %v, v %v", found, aside, err, v)
	}
	if b, err := os.ReadFile(aside); err != nil || string(b) != `{"p":[{"id":"a"` {
		t.Errorf("kept %q %v", b, err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the damaged file is still in place, for the next save to write over")
	}
	if got := statefile.SetAside(); len(got) == 0 || got[len(got)-1] != aside {
		t.Errorf("not listed for the log: %v", got)
	}

	if err := statefile.Save(path, map[string]int{"a": 1}); err != nil {
		t.Fatal(err)
	}
	var sound map[string]int
	if found, aside, err := statefile.Recover(path, &sound); !found || aside != "" || err != nil || sound["a"] != 1 {
		t.Errorf("a sound file: %v %q %v %v", found, aside, err, sound)
	}
	if found, aside, err := statefile.Recover(filepath.Join(dir, "none.json"), &sound); found || aside != "" || err != nil {
		t.Errorf("a missing file: %v %q %v", found, aside, err)
	}
}

// Every way a crash or a full disk leaves a file is damage, not a file to
// start from: empty, cut short, zeros where the contents were, or another
// shape of JSON.
func TestEveryKindOfDamageIsMovedAside(t *testing.T) {
	for name, data := range map[string]string{
		"empty":      "",
		"cut short":  `{"a":[1,2`,
		"zeros":      "\x00\x00\x00\x00",
		"other JSON": `[1,2]`,
		"two values": `{} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			v := map[string]any{}
			found, aside, err := statefile.Recover(path, &v)
			if err != nil || found || aside == "" {
				t.Fatalf("found %v, aside %q, err %v", found, aside, err)
			}
		})
	}
}

func TestDamagedListsWhatWasMovedAside(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"sessions.json", filepath.Join("history", "commits.json"), "fine.json"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o700); err != nil {
			t.Fatal(err)
		}
		data := "{"
		if p == "fine.json" {
			data = "{}"
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if _, _, err := statefile.Recover(filepath.Join(dir, p), &v); err != nil {
			t.Fatal(err)
		}
	}
	got, err := statefile.Damaged(dir)
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	for _, p := range got {
		if !strings.Contains(p, "sessions.json.damaged-") && !strings.Contains(p, "commits.json.damaged-") {
			t.Errorf("listed %s", p)
		}
	}
}
