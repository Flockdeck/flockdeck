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
