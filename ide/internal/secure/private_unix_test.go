//go:build !windows && !js

package secure

import (
	"os"
	"path/filepath"
	"testing"
)

// The host keys let whoever reads them act as the host, so their folder is the
// user's alone and the keys are readable by the user alone.
func TestTheHostKeysAreTheUsersAlone(t *testing.T) {
	dir := t.TempDir()
	if _, err := EnsureHostIdentity(dir); err != nil {
		t.Fatal(err)
	}
	keys := filepath.Join(dir, identityDir)
	for path, want := range map[string]os.FileMode{
		keys:                           0o700,
		filepath.Join(keys, mldsaFile): 0o600,
		filepath.Join(keys, edFile):    0o600,
	} {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != want {
			t.Errorf("%s: %v, want %v", path, fi.Mode().Perm(), want)
		}
	}
}
